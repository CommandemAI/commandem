package agymodel

import (
	"slices"
	"strings"
)

// AntigravityModelFamily groups the exact selectors from one account catalog
// by the model name shown in the picker.
type AntigravityModelFamily struct {
	ID       string                            `json:"id"`
	Label    string                            `json:"label"`
	Variants map[string]string                 `json:"variants"`
	Choices  map[string]AntigravityModelChoice `json:"choices"`
}

// AntigravityModelChoice is the catalog's wire-ready resolution of one
// requested effort. The desktop attaches it to the specific turn.
type AntigravityModelChoice struct {
	Selector        string `json:"selector"`
	RequestedEffort string `json:"requested_effort,omitempty"`
	AppliedEffort   string `json:"applied_effort,omitempty"`
}

var antigravityEffortLevels = []string{"minimal", "low", "medium", "high", "xhigh", "max", "ultra"}

func AntigravityModelFamilies(models []string, labels map[string]string) []AntigravityModelFamily {
	var families []AntigravityModelFamily
	index := make(map[string]int, len(models))
	for _, selector := range models {
		base, effort := antigravityModelBase(selector)
		label := labels[selector]
		if effort != "" {
			if at := strings.LastIndex(label, " ("); at >= 0 && strings.EqualFold(label[at+2:], effort+")") {
				label = label[:at]
			}
		}
		i, exists := index[base]
		if !exists {
			i = len(families)
			index[base] = i
			families = append(families, AntigravityModelFamily{ID: base, Label: label, Variants: map[string]string{}})
		}
		if effort == "" {
			families[i].Label = label
		}
		families[i].Variants[effort] = selector
	}
	for i := range families {
		families[i].Choices = antigravityEffortChoices(families[i].Variants)
	}
	return families
}

func antigravityModelBase(selector string) (base, effort string) {
	index := strings.LastIndexByte(selector, '-')
	if index > 0 {
		suffix := selector[index+1:]
		for _, level := range antigravityEffortLevels {
			if suffix == level {
				return selector[:index], suffix
			}
		}
	}
	return selector, ""
}

func IsAntigravityModelEffort(effort string) bool {
	return slices.Contains(antigravityEffortLevels, effort)
}

func antigravityEffortChoices(variants map[string]string) map[string]AntigravityModelChoice {
	choices := make(map[string]AntigravityModelChoice, len(antigravityEffortLevels)+1)
	for requestedRank, requested := range antigravityEffortLevels {
		bestDistance := len(antigravityEffortLevels)
		choice := AntigravityModelChoice{Selector: variants[""], RequestedEffort: requested}
		for offeredRank, offered := range antigravityEffortLevels {
			selector := variants[offered]
			distance := max(requestedRank-offeredRank, offeredRank-requestedRank)
			if selector != "" && distance < bestDistance {
				bestDistance = distance
				choice.Selector, choice.AppliedEffort = selector, offered
			}
		}
		choices[requested] = choice
	}
	choice := choices["medium"]
	choice.RequestedEffort = ""
	if selector := variants[""]; selector != "" {
		choice.Selector, choice.AppliedEffort = selector, ""
	}
	choices["default"] = choice
	return choices
}
