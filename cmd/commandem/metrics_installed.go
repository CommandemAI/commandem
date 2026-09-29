package main

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/interactionevents"
)

var installedCommandemInfoPath = "/Applications/Commandem.app/Contents/Info.plist"

type installedAppRelease struct {
	Version  string `json:"version"`
	Build    string `json:"build"`
	Revision string `json:"revision"`
}

type installedAppVerification struct {
	SchemaVersion  int                                  `json:"schema_version"`
	Kind           string                               `json:"kind"`
	Status         string                               `json:"status"`
	Release        *installedAppRelease                 `json:"release,omitempty"`
	ObservedStages []string                             `json:"observed_stages,omitempty"`
	MissingStages  []string                             `json:"missing_stages,omitempty"`
	Cohort         *interactionevents.AppReleaseMetrics `json:"cohort,omitempty"`
	Limitation     string                               `json:"limitation"`
	FailureClass   string                               `json:"failure_class,omitempty"`
}

func verifyInstalledApp(report interactionevents.Report) installedAppVerification {
	return verifyInstalledAppAt(installedCommandemInfoPath, report)
}

func verifyInstalledAppAt(infoPath string, report interactionevents.Report) installedAppVerification {
	verification := installedAppVerification{
		SchemaVersion: 1,
		Kind:          "commandem.installed-app-field-evidence",
		Status:        "unavailable",
		Limitation:    "This read-only check does not open or restart Commandem and cannot prove banner visibility, OS expiration, or freeze causation.",
	}
	release, failureClass := readInstalledAppRelease(infoPath)
	if failureClass != "" {
		verification.FailureClass = failureClass
		return verification
	}
	verification.Release = &release
	verification.Status = "pending_normal_launch"
	verification.MissingStages = []string{"launched", "launch_ready", "first_usable"}
	if report.App == nil {
		return verification
	}
	for i := range report.App.Releases {
		cohort := &report.App.Releases[i]
		if cohort.Version != release.Version || cohort.Build != release.Build || cohort.Revision != release.Revision {
			continue
		}
		verification.Cohort = cohort
		verification.Status = "incomplete"
		verification.ObservedStages = nil
		verification.MissingStages = nil
		for _, stage := range []struct {
			name     string
			observed bool
		}{
			{name: "launched", observed: cohort.Launches > 0},
			{name: "launch_ready", observed: cohort.LaunchReady > 0},
			{name: "first_usable", observed: cohort.FirstUsable > 0},
		} {
			if stage.observed {
				verification.ObservedStages = append(verification.ObservedStages, stage.name)
			} else {
				verification.MissingStages = append(verification.MissingStages, stage.name)
			}
		}
		if len(verification.MissingStages) == 0 {
			verification.Status = "verified"
		}
		return verification
	}
	return verification
}

func readInstalledAppRelease(infoPath string) (installedAppRelease, string) {
	f, err := os.Open(infoPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return installedAppRelease{}, "not_installed"
		}
		return installedAppRelease{}, "unreadable_bundle"
	}
	defer f.Close()

	values, err := decodeTopLevelPlistStrings(f)
	if err != nil {
		return installedAppRelease{}, "invalid_plist"
	}
	release := installedAppRelease{
		Version:  strings.TrimSpace(values["CFBundleShortVersionString"]),
		Build:    strings.TrimSpace(values["CFBundleVersion"]),
		Revision: strings.TrimSpace(values["CommandemGitCommit"]),
	}
	if release.Version == "" || release.Build == "" || release.Revision == "" {
		return installedAppRelease{}, "missing_release_fields"
	}
	return release, ""
}

// Info.plist is emitted as XML by the release builder. Read only scalar values
// from its outer dictionary so nested document declarations cannot shadow the
// three release fields.
func decodeTopLevelPlistStrings(r io.Reader) (map[string]string, error) {
	decoder := xml.NewDecoder(r)
	values := map[string]string{}
	dictDepth := 0
	pendingKey := ""
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return values, nil
		}
		if err != nil {
			return nil, err
		}
		switch element := token.(type) {
		case xml.StartElement:
			switch element.Name.Local {
			case "dict":
				dictDepth++
				if dictDepth != 1 {
					pendingKey = ""
				}
			case "key":
				if dictDepth != 1 {
					continue
				}
				if err := decoder.DecodeElement(&pendingKey, &element); err != nil {
					return nil, err
				}
			case "string", "integer":
				if dictDepth != 1 || pendingKey == "" {
					continue
				}
				var value string
				if err := decoder.DecodeElement(&value, &element); err != nil {
					return nil, err
				}
				values[pendingKey] = value
				pendingKey = ""
			default:
				if dictDepth == 1 {
					pendingKey = ""
				}
			}
		case xml.EndElement:
			if element.Name.Local == "dict" {
				dictDepth--
			}
		}
	}
}

func printInstalledAppVerification(v installedAppVerification) {
	if v.Release == nil {
		fmt.Printf("Installed app field evidence: unavailable (%s). Commandem was not opened or restarted.\n", v.FailureClass)
		return
	}
	fmt.Printf("Installed app field evidence: %s · %s (%s, %.8s)\n",
		strings.ReplaceAll(v.Status, "_", " "), v.Release.Version, v.Release.Build, v.Release.Revision)
	if len(v.ObservedStages) > 0 {
		fmt.Printf("  observed: %s\n", strings.Join(v.ObservedStages, ", "))
	}
	if len(v.MissingStages) > 0 {
		fmt.Printf("  missing: %s\n", strings.Join(v.MissingStages, ", "))
		fmt.Println("  next: after the owner's next normal app launch, rerun commandem metrics --verify-installed")
	}
	fmt.Println("  limitation: " + v.Limitation)
}
