package llm

// System awareness for model-capability evaluation.
//
// inferLocalTier reads a model NAME; this file reads the MACHINE. The two
// compose: a model's tier is meaningless if the weights don't fit in RAM, and
// a "free local" route is a bad answer while the machine is saturated (the
// 2026-07-17 incident: routing chose local/high while a training job + build
// bursts held load at 11/16 -- the router was blind to all of it).
//
// Everything here is FREE and DETERMINISTIC (sysctl / procfs reads, no model
// calls), same doctrine as EstimateComplexity. Estimates are honest
// approximations from the model name (params x bytes-per-param for the
// quant); an explicit COMMANDEM_LOCAL_LLM_TIER still overrides everything.

import (
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// moeActiveRE matches the active-params suffix of MoE model names
// (qwen3:30b-a3b = 30B total, 3B active).
var moeActiveRE = regexp.MustCompile(`(\d+)b-a(\d+)b`)

// quantRE matches a quantization tag in a model name (q4_K_M, q8_0, ...).
var quantRE = regexp.MustCompile(`q(\d)`)

// bytesPerParam estimates GB of weights per billion params for the quant
// named in the model string. Ollama's default pull is ~q4_K_M.
func bytesPerParam(model string) float64 {
	m := strings.ToLower(model)
	if strings.Contains(m, "f16") || strings.Contains(m, "fp16") {
		return 2.1
	}
	if q := quantRE.FindStringSubmatch(m); q != nil {
		switch q[1] {
		case "8":
			return 1.06
		case "6":
			return 0.85
		case "5":
			return 0.72
		case "3":
			return 0.49
		case "2":
			return 0.40
		}
	}
	// 0.60, not 0.65: q4_K_M files run ~0.60 GB/B, and the labeled corpus
	// caught 0.65 misclassifying 7B-on-8GB as "exceeds" when ollama's own
	// stated minimum for 7B is 8GB (i.e. tight, not impossible).
	return 0.60 // q4-class default
}

// EstimateWeightsGB estimates the resident size of a local model from its
// name: total params (MoE models load ALL experts, so the total drives RAM
// even when few are active) x quant bytes, plus a KV-cache/runtime overhead.
// 0 if the name carries no parameter count.
func EstimateWeightsGB(model string) float64 {
	m := strings.ToLower(strings.TrimSpace(model))
	b := 0
	if mt := localSizeRE.FindStringSubmatch(m); mt != nil {
		b, _ = strconv.Atoi(mt[1])
	}
	if b == 0 {
		return 0
	}
	return float64(b)*bytesPerParam(m) + 1.5
}

// ParamBillions parses the parameter count named in a model string
// ("...:32b", "llama3.2:3b" -> 3, true). false when the name encodes nothing
// usable, so a caller can fall back rather than print a 0 it never measured.
func ParamBillions(model string) (int, bool) {
	m := strings.ToLower(strings.TrimSpace(model))
	if mt := localSizeRE.FindStringSubmatch(m); mt != nil {
		if b, err := strconv.Atoi(mt[1]); err == nil {
			return b, true
		}
	}
	return 0, false
}

// quantTagRE pulls a full quantization tag (q4_K_M, q8_0, ...) out of a model
// name for DISPLAY. bytesPerParam above only needs the leading digit to
// estimate size; this is the human-readable label a "Local models" list
// shows next to a model.
var quantTagRE = regexp.MustCompile(`(?i)q\d(?:_[a-z0-9]+)*`)

// QuantTag returns the quantization tag named in a model string ("" when
// none is named -- an f16/fp16 full-precision pull, or a name that simply
// omits it).
func QuantTag(model string) string {
	m := strings.ToLower(model)
	switch {
	case strings.Contains(m, "fp16"):
		return "fp16"
	case strings.Contains(m, "f16"):
		return "f16"
	}
	return quantTagRE.FindString(m)
}

// FitVerdict classifies a model's estimated footprint against a RAM budget.
// On Apple Silicon the GPU shares unified memory with everything else, so a
// model near total RAM starves the system before it fails outright.
func FitVerdict(model string, ramGB float64) string {
	if ramGB <= 0 {
		return ""
	}
	w := EstimateWeightsGB(model)
	if w == 0 {
		return ""
	}
	switch {
	case w > ramGB*0.75:
		return "exceeds" // will swap/fail; unusable in practice
	case w > ramGB*0.55:
		return "tight" // loads, but starves everything else
	default:
		return ""
	}
}

// ActiveParamsTemper reports whether the model is a MoE whose ACTIVE params
// sit a class below its total (qwen3:30b-a3b): quality does not track total
// params the way a dense model's does, so a name-inferred "high" deserves a
// caveat. Advisory only -- the tier is not silently changed (an explicit
// COMMANDEM_LOCAL_LLM_TIER is the override lever).
func ActiveParamsTemper(model string) string {
	if mt := moeActiveRE.FindStringSubmatch(strings.ToLower(model)); mt != nil {
		total, _ := strconv.Atoi(mt[1])
		active, _ := strconv.Atoi(mt[2])
		if total >= 27 && active < 7 {
			return fmt.Sprintf("MoE: %dB total but only %dB active per token; expect below dense-%dB quality (set COMMANDEM_LOCAL_LLM_TIER to override)", total, active, total)
		}
	}
	return ""
}

// SystemRAMGB returns the machine's physical memory in GB (0 if unknown).
func SystemRAMGB() float64 {
	if v := ramBytes(); v > 0 {
		return float64(v) / (1 << 30)
	}
	return 0
}

// LoadAvg1 is the exported 1-minute load average (0 if unknown), for callers
// outside this package (internal/sysmon). The platform reader stays unexported.
func LoadAvg1() float64 { return loadAvg1() }

// LoadPerCore returns the 1-minute load average divided by logical cores
// (0 if unknown). >1.0 means runnable work exceeds cores: the machine is
// saturated and local inference will contend for every token.
func LoadPerCore() float64 {
	l := loadAvg1()
	if l <= 0 {
		return 0
	}
	return l / float64(runtime.NumCPU())
}

// ModelNote is the PER-MODEL half of the system advisories: RAM fit + MoE
// temper. Machine-global saturation lives in SaturationNote so a model list
// prints it once, not per row.
func ModelNote(model string) string {
	var notes []string
	ram := SystemRAMGB()
	switch FitVerdict(model, ram) {
	case "exceeds":
		notes = append(notes, fmt.Sprintf("~%.0fGB weights EXCEED this machine's %.0fGB RAM: it will swap or fail; pick a smaller model", EstimateWeightsGB(model), ram))
	case "tight":
		notes = append(notes, fmt.Sprintf("~%.0fGB weights are tight on %.0fGB RAM: expect pressure while it serves", EstimateWeightsGB(model), ram))
	}
	if t := ActiveParamsTemper(model); t != "" {
		notes = append(notes, t)
	}
	return strings.Join(notes, "; ")
}

// SaturationNote is the machine-global advisory ("" when the machine is
// comfortable). 0.6, not "all cores busy": the calibrating incident felt
// unusable at load 11/16 (0.69) -- interactive machines degrade well before
// full saturation (pinned single-thread hogs + compositor contention).
func SaturationNote() string {
	if lpc := LoadPerCore(); lpc > 0.6 {
		return fmt.Sprintf("machine is saturated (load/core %.1f): local inference will contend; on-device/cloud may respond faster right now", lpc)
	}
	return ""
}

// SystemNote composes the system-awareness advisories for a local model
// choice: fit against this machine's RAM, MoE temper, and current
// saturation. Empty when nothing needs saying. Shown by `commandem model`
// and `commandem route`; fit also caps the effective tier (see
// EffectiveLocalTier).
func SystemNote(model string) string {
	var notes []string
	if m := ModelNote(model); m != "" {
		notes = append(notes, m)
	}
	if s := SaturationNote(); s != "" {
		notes = append(notes, s)
	}
	return strings.Join(notes, "; ")
}

// envRAMOverride lets tests pin the RAM reading (and users on exotic setups
// correct it). COMMANDEM_SYSTEM_RAM_GB.
func envRAMOverride() float64 {
	if v := strings.TrimSpace(os.Getenv("COMMANDEM_SYSTEM_RAM_GB")); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
			return f
		}
	}
	return 0
}
