package experiment

import (
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

const MaxLifecycleManifestBytes int64 = 8 << 20

const (
	FindingPaidWithoutPreregistration = "paid_without_preregistration"
	FindingPaidWithoutOwnerApproval   = "paid_without_owner_approval"
	FindingSpendNearCap               = "spend_near_cap"
	FindingDoneWithoutResults         = "done_without_results"
)

// OwnerApproval records human words and scope, not an authenticated signature.
type OwnerApproval struct {
	Date   string `toml:"date" json:"date,omitempty"`
	Quote  string `toml:"quote" json:"quote,omitempty"`
	Scope  string `toml:"scope" json:"scope,omitempty"`
	Source string `toml:"source" json:"source,omitempty"`
}

type LifecycleCriterion struct {
	Name        string   `toml:"name" json:"name"`
	Requirement string   `toml:"requirement" json:"requirement,omitempty"`
	Verdict     string   `toml:"verdict" json:"verdict,omitempty"`
	Evidence    []string `toml:"evidence" json:"evidence,omitempty"`
}

type LifecycleFinding struct {
	Code    string `json:"code"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

// Declaration stays embedded for compatibility. Explicit nullable money fields
// distinguish unknown from zero and keep invalid nonfinite values out of JSON.
type LifecycleRow struct {
	Declaration
	Project       string             `json:"project"`
	Ref           string             `json:"ref"`
	MissionRef    string             `json:"mission_ref,omitempty"`
	CapUSD        *float64           `json:"cap_usd"`
	SpendUSD      *float64           `json:"spend_usd"`
	Findings      []LifecycleFinding `json:"findings"`
	UnknownFields []string           `json:"unknown_fields"`
	NextStep      string             `json:"next_step"`
}

type LifecycleTotals struct {
	Total               int     `json:"total"`
	KnownCapCount       int     `json:"known_cap_count"`
	UnknownCapCount     int     `json:"unknown_cap_count"`
	KnownCapUSD         float64 `json:"known_cap_usd"`
	ReportedSpendCount  int     `json:"reported_spend_count"`
	EstimatedSpendCount int     `json:"estimated_spend_count"`
	UnknownSpendCount   int     `json:"unknown_spend_count"`
	ReportedSpendUSD    float64 `json:"reported_spend_usd"`
	EstimatedSpendUSD   float64 `json:"estimated_spend_usd"`
}

type LifecycleSummary struct {
	LifecycleTotals
	StatusCounts map[string]int             `json:"status_counts"`
	ByRoute      map[string]LifecycleTotals `json:"by_route"`
	FindingCount int                        `json:"finding_count"`
}

type Ledger struct {
	Experiments       []LifecycleRow         `json:"experiments"`
	SourceErrors      []FleetManifestError   `json:"source_errors"`
	RepositoryAliases []FleetRepositoryAlias `json:"repository_aliases"`
	Summary           LifecycleSummary       `json:"summary"`
}

// ReadLifecycle reads only bounded manifest metadata. It never ingests Results,
// reads data_paths, fetches evidence, or executes regeneration commands.
func ReadLifecycle(manifest, project string) ([]LifecycleRow, error) {
	declarations, err := readLifecycleDeclarations(manifest)
	if err != nil {
		return nil, err
	}
	rows := make([]LifecycleRow, 0, len(declarations))
	for _, d := range declarations {
		rows = append(rows, ReviewLifecycle(filepath.Dir(manifest), project, d))
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	return rows, nil
}

func readLifecycleDeclarations(manifest string) ([]Declaration, error) {
	// Reject an ordinary existing FIFO/device/directory before Open can block.
	// Retain descriptor checks below; this is not a race-proof open deadline.
	before, err := os.Stat(manifest)
	if err != nil {
		return nil, fmt.Errorf("stat experiment manifest: %w", err)
	}
	if !before.Mode().IsRegular() || before.Size() > MaxLifecycleManifestBytes {
		return nil, fmt.Errorf("experiment manifest must be a regular file no larger than 8 MiB")
	}
	file, err := os.Open(manifest)
	if err != nil {
		return nil, fmt.Errorf("read experiment manifest: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat experiment manifest: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() > MaxLifecycleManifestBytes {
		return nil, fmt.Errorf("experiment manifest must be a regular file no larger than 8 MiB")
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxLifecycleManifestBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read experiment manifest: %w", err)
	}
	if int64(len(data)) > MaxLifecycleManifestBytes {
		return nil, fmt.Errorf("experiment manifest exceeds 8 MiB")
	}
	var config struct {
		Experiments []Declaration `toml:"experiment"`
	}
	if _, err := toml.Decode(string(data), &config); err != nil {
		// Decoder errors can quote source values. Disclose the parse failure
		// without returning arbitrary manifest contents to fleet surfaces.
		return nil, fmt.Errorf("parse experiment manifest: invalid TOML or experiment field type")
	}
	seen := map[string]bool{}
	for _, d := range config.Experiments {
		if strings.TrimSpace(d.Name) == "" || seen[d.Name] {
			return nil, fmt.Errorf("empty or duplicate experiment name")
		}
		seen[d.Name] = true
	}
	return config.Experiments, nil
}

// CollectLifecycle keeps project/name identity and existing repository alias
// rules. A bad source is disclosed without suppressing other valid projects.
func CollectLifecycle(refs []ManifestRef) Ledger {
	ledger := Ledger{Experiments: []LifecycleRow{}, SourceErrors: []FleetManifestError{}, RepositoryAliases: []FleetRepositoryAlias{}}
	refs = append([]ManifestRef{}, refs...)
	sort.Slice(refs, func(i, j int) bool {
		iLinked := isLinkedWorktree(filepath.Dir(refs[i].Path))
		jLinked := isLinkedWorktree(filepath.Dir(refs[j].Path))
		if iLinked != jLinked {
			return !iLinked
		}
		if refs[i].Project != refs[j].Project {
			return refs[i].Project < refs[j].Project
		}
		return refs[i].Path < refs[j].Path
	})
	seenProjects := map[string]bool{}
	seenRepositories := map[string]string{}
	for _, ref := range refs {
		if strings.TrimSpace(ref.Project) == "" || seenProjects[ref.Project] {
			ledger.SourceErrors = append(ledger.SourceErrors, FleetManifestError{Project: ref.Project, Path: ref.Path, Error: "empty or duplicate project name"})
			continue
		}
		seenProjects[ref.Project] = true
		repository, err := repositoryIdentity(filepath.Dir(ref.Path))
		if err != nil {
			ledger.SourceErrors = append(ledger.SourceErrors, FleetManifestError{Project: ref.Project, Path: ref.Path, Error: "resolve repository identity"})
			continue
		}
		if canonical, exists := seenRepositories[repository]; exists {
			ledger.RepositoryAliases = append(ledger.RepositoryAliases, FleetRepositoryAlias{Project: ref.Project, Canonical: canonical})
			continue
		}
		rows, err := ReadLifecycle(ref.Path, ref.Project)
		if err != nil {
			ledger.SourceErrors = append(ledger.SourceErrors, FleetManifestError{Project: ref.Project, Path: ref.Path, Error: err.Error()})
			continue
		}
		// An unreadable source must not hide a later readable alias.
		seenRepositories[repository] = ref.Project
		ledger.Experiments = append(ledger.Experiments, rows...)
	}
	sort.Slice(ledger.Experiments, func(i, j int) bool { return ledger.Experiments[i].Ref < ledger.Experiments[j].Ref })
	sort.Slice(ledger.SourceErrors, func(i, j int) bool {
		if ledger.SourceErrors[i].Project != ledger.SourceErrors[j].Project {
			return ledger.SourceErrors[i].Project < ledger.SourceErrors[j].Project
		}
		return ledger.SourceErrors[i].Path < ledger.SourceErrors[j].Path
	})
	ledger.Summary = SummarizeLifecycle(ledger.Experiments)
	return ledger
}

func ReviewLifecycle(root, project string, d Declaration) LifecycleRow {
	row := LifecycleRow{Declaration: d, Project: project, Ref: project + "::" + d.Name,
		CapUSD: lifecycleMoney(d.CapUSD), SpendUSD: lifecycleMoney(d.SpendUSD),
		Findings: FindingsForLifecycle(root, d), UnknownFields: []string{}, NextStep: "Review the recorded study evidence."}
	if strings.TrimSpace(d.MissionID) != "" {
		row.MissionRef = project + "@" + d.MissionID
	}
	unknown := func(field string, missing bool) {
		if missing {
			row.UnknownFields = append(row.UnknownFields, field)
		}
	}
	unknown("status", strings.TrimSpace(d.Status) == "")
	unknown("status_source", strings.TrimSpace(d.StatusSource) == "")
	unknown("mission_id", strings.TrimSpace(d.MissionID) == "")
	unknown("prereg_path", strings.TrimSpace(d.PreregPath) == "")
	unknown("models", !hasLifecycleText(d.Models))
	unknown("billing_route", strings.TrimSpace(d.BillingRoute) == "")
	unknown("cap_usd", row.CapUSD == nil)
	unknown("spend_usd", row.SpendUSD == nil)
	unknown("spend_source", strings.TrimSpace(d.SpendSource) == "")
	unknown("owner_approval", !recordedOwnerApproval(d.OwnerApproval))
	if len(row.Findings) > 0 {
		row.NextStep = row.Findings[0].Message
	}
	return row
}

// FindingsForLifecycle is advisory. It never blocks metadata reads, certifies
// model delivery, or upgrades a criterion verdict to execution permission.
func FindingsForLifecycle(root string, d Declaration) []LifecycleFinding {
	findings := requiredLifecycleFindings(root, d)
	add := func(code, field, message string) {
		findings = append(findings, LifecycleFinding{Code: code, Field: field, Message: message})
	}
	switch d.Status {
	case "draft", "preregistered", "sample_validated", "approved", "running", "done", "parked", "abandoned":
	case "":
		add("missing_status", "status", "Record the study's lifecycle status and its source.")
	default:
		add("unknown_status", "status", "Review the unrecognized lifecycle status; it has been retained.")
	}
	switch d.BillingRoute {
	case "api_credits", "aws_bedrock", "local", "subscription":
	default:
		add("unknown_billing_route", "billing_route", "Record the billing route without inferring it from spend or provider.")
	}
	if strings.TrimSpace(d.PreregPath) != "" && !usableLifecyclePrereg(root, d.PreregPath) {
		add("unusable_preregistration", "prereg_path", "Use a contained regular project file for preregistration; the recorded reference is unusable.")
	}
	if d.CapUSD != nil && lifecycleMoney(d.CapUSD) == nil {
		add("invalid_cap_usd", "cap_usd", "Record a finite nonnegative study cap.")
	}
	if d.SpendUSD != nil && lifecycleMoney(d.SpendUSD) == nil {
		add("invalid_spend_usd", "spend_usd", "Record finite nonnegative spend, or leave it unknown.")
	}
	if d.SpendUSD != nil {
		if d.SpendSource != "reported" && d.SpendSource != "estimate" {
			add("unknown_spend_source", "spend_source", "Label recorded spend as reported or estimate.")
		}
		if !hasLifecycleText(d.SpendEvidence) {
			add("missing_spend_evidence", "spend_evidence", "Cite the source and scope of recorded spend.")
		}
	}
	if d.ExecutionPhase != "" && d.ExecutionPhase != "prepare" && d.ExecutionPhase != "sample" && d.ExecutionPhase != "full" {
		add("unknown_execution_phase", "execution_phase", "Review the unrecognized explicit study intent.")
	}
	for i, c := range d.Criteria {
		name, verdict := c.Name, c.Verdict
		if strings.TrimSpace(name) == "" {
			name = fmt.Sprintf("unnamed criterion %d", i+1)
		}
		if strings.TrimSpace(verdict) == "" {
			verdict = "not recorded"
		}
		if c.Verdict != "pass" {
			add("criterion_not_passed", fmt.Sprintf("criteria[%d]", i), fmt.Sprintf("Review criterion %q with recorded verdict %q: it is missing, negative or unqualified.", name, verdict))
		}
		if !hasLifecycleText(c.Evidence) {
			add("missing_criterion_evidence", fmt.Sprintf("criteria[%d]", i), fmt.Sprintf("Cite evidence for criterion %q with recorded verdict %q.", name, verdict))
		}
	}
	return findings
}

// Keep the four required findings in one small body for an explicit semantic
// omission control. Production callers always go through FindingsForLifecycle.
func requiredLifecycleFindings(root string, d Declaration) []LifecycleFinding {
	findings := []LifecycleFinding{}
	if d.BillingRoute != "local" {
		if !usableLifecyclePrereg(root, d.PreregPath) {
			findings = append(findings, LifecycleFinding{Code: FindingPaidWithoutPreregistration, Field: "prereg_path", Message: "Record a usable project preregistration before paid study execution."})
		}
		if !recordedOwnerApproval(d.OwnerApproval) {
			findings = append(findings, LifecycleFinding{Code: FindingPaidWithoutOwnerApproval, Field: "owner_approval", Message: "Record the owner's study approval with its human scope and source."})
		}
	}
	capUSD, spendUSD := lifecycleMoney(d.CapUSD), lifecycleMoney(d.SpendUSD)
	if capUSD != nil && spendUSD != nil && *spendUSD >= 0.8*(*capUSD) {
		findings = append(findings, LifecycleFinding{Code: FindingSpendNearCap, Field: "spend_usd", Message: "Review recorded spend at or above 80% of the study cap; this is not billing enforcement."})
	}
	if d.Status == "done" && !hasLifecycleText(d.ResultsPaths) && !hasLifecycleText(d.Results) {
		findings = append(findings, LifecycleFinding{Code: FindingDoneWithoutResults, Field: "results_paths", Message: "Link the completed study's result document or legacy result source."})
	}
	return findings
}

// CheckStudyPrerequisites is a recorded-prerequisite check for explicit intent.
// It does not enforce criteria, model/route delivery, human scope or study caps.
func CheckStudyPrerequisites(root string, d Declaration, phase string) error {
	switch phase {
	case "", "prepare":
		return nil
	case "sample", "full":
	default:
		return fmt.Errorf("experiment %q: unrecognized explicit execution phase", d.Name)
	}
	if d.BillingRoute == "local" {
		return nil
	}
	missing := []string{}
	if !usableLifecyclePrereg(root, d.PreregPath) {
		missing = append(missing, "missing_preregistration")
	}
	if !recordedOwnerApproval(d.OwnerApproval) {
		missing = append(missing, "missing_owner_approval")
	}
	if len(missing) > 0 {
		return fmt.Errorf("experiment %q %s refused: %s", d.Name, phase, strings.Join(missing, ", "))
	}
	return nil
}

func usableLifecyclePrereg(root, relative string) bool {
	if strings.TrimSpace(relative) == "" {
		return false
	}
	path, err := experimentPath(root, relative)
	if err != nil {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() <= 32<<20
}

func recordedOwnerApproval(approval *OwnerApproval) bool {
	return approval != nil && strings.TrimSpace(approval.Date) != "" && strings.TrimSpace(approval.Quote) != "" && strings.TrimSpace(approval.Scope) != "" && strings.TrimSpace(approval.Source) != ""
}

func lifecycleMoney(value *float64) *float64 {
	if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) || *value < 0 {
		return nil
	}
	return value
}

func hasLifecycleText(values []string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}

// SummarizeLifecycle keeps reported and estimated amounts separate. Pass the
// collector's deduplicated rows; same-name studies in distinct projects remain
// distinct and aliases are disclosed by Ledger rather than pooled as studies.
func SummarizeLifecycle(rows []LifecycleRow) LifecycleSummary {
	summary := LifecycleSummary{StatusCounts: map[string]int{}, ByRoute: map[string]LifecycleTotals{}}
	for _, row := range rows {
		status := row.Status
		if status == "" {
			status = "unknown"
		}
		summary.StatusCounts[status]++
		summary.FindingCount += len(row.Findings)
		addLifecycleTotal(&summary.LifecycleTotals, row)
		route := row.BillingRoute
		if route == "" {
			route = "unknown"
		}
		totals := summary.ByRoute[route]
		addLifecycleTotal(&totals, row)
		summary.ByRoute[route] = totals
	}
	return summary
}

func addLifecycleTotal(totals *LifecycleTotals, row LifecycleRow) {
	totals.Total++
	if capUSD := lifecycleMoney(row.CapUSD); capUSD != nil {
		totals.KnownCapCount++
		totals.KnownCapUSD += *capUSD
	} else {
		totals.UnknownCapCount++
	}
	spendUSD := lifecycleMoney(row.SpendUSD)
	switch {
	case spendUSD != nil && row.SpendSource == "reported":
		totals.ReportedSpendCount++
		totals.ReportedSpendUSD += *spendUSD
	case spendUSD != nil && row.SpendSource == "estimate":
		totals.EstimatedSpendCount++
		totals.EstimatedSpendUSD += *spendUSD
	default:
		totals.UnknownSpendCount++
	}
}

// LifecycleMeasurementSpend derives provenance from supplied measurement data
// only. It never fetches pricing, resolves model aliases or inspects accounts.
func LifecycleMeasurementSpend(reportedUSD *float64, inputTokens, outputTokens int64, inputPerMillionUSD, outputPerMillionUSD *float64) (amount *float64, source string, err error) {
	if inputTokens < 0 || outputTokens < 0 {
		return nil, "", fmt.Errorf("token counts must be nonnegative")
	}
	for _, value := range []*float64{reportedUSD, inputPerMillionUSD, outputPerMillionUSD} {
		if value != nil && lifecycleMoney(value) == nil {
			return nil, "", fmt.Errorf("reported cost and supplied rates must be finite and nonnegative")
		}
	}
	if reportedUSD != nil {
		value := *reportedUSD
		return &value, "reported", nil
	}
	if inputPerMillionUSD == nil || outputPerMillionUSD == nil {
		return nil, "", nil
	}
	value := float64(inputTokens)/1_000_000*(*inputPerMillionUSD) + float64(outputTokens)/1_000_000*(*outputPerMillionUSD)
	if lifecycleMoney(&value) == nil {
		return nil, "", fmt.Errorf("estimated cost is not finite")
	}
	return &value, "estimate", nil
}
