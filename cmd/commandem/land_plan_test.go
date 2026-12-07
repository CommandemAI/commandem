package main

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestLandAdmissionTranscript(t *testing.T) {
	for _, scenario := range []string{"open", "held", "hold-before-write", "conflict", "dirty", "wrong-branch", "head-moved", "hook-refusal"} {
		t.Run(scenario, func(t *testing.T) {
			checks, heads, writes := 0, 0, 0
			guard := func() error {
				checks++
				if scenario == "held" || (scenario == "hold-before-write" && checks == 2) {
					return errors.New("write window held")
				}
				return nil
			}
			git := func(write bool, args ...string) (string, error) {
				if write {
					writes++
					want := []string{"merge", "--no-ff", "--no-edit", "-m", "chore(merge): fixture", "--", strings.Repeat("b", 40)}
					if checks != 2 || !reflect.DeepEqual(args, want) {
						t.Fatalf("unguarded/unpinned mutation: %v checks=%d", args, checks)
					}
					if scenario == "hook-refusal" {
						return "hook refused", errors.New("hook failed")
					}
					return "merged fixture", nil
				}
				switch args[0] {
				case "symbolic-ref":
					if scenario == "wrong-branch" {
						return "agent/fixture", nil
					}
					return "main", nil
				case "status":
					if scenario == "dirty" {
						return "?? preserved", nil
					}
					return "", nil
				case "rev-parse":
					if args[len(args)-1] == "HEAD" {
						heads++
						if scenario == "head-moved" && heads == 2 {
							return strings.Repeat("c", 40), nil
						}
						return strings.Repeat("a", 40), nil
					}
					return strings.Repeat("b", 40), nil
				case "merge-tree":
					if scenario == "conflict" {
						return "", errors.New("conflict")
					}
					return "tree", nil
				default:
					t.Fatalf("unexpected command %v", args)
				}
				return "", nil
			}
			_, err := runLand("bbbbbbb", "chore(merge): fixture", guard, git)
			if (err == nil) != (scenario == "open") {
				t.Fatalf("result %v", err)
			}
			wantWrites := 0
			if scenario == "open" || scenario == "hook-refusal" {
				wantWrites = 1
			}
			if writes != wantWrites {
				t.Fatalf("writes=%d want=%d", writes, wantWrites)
			}
		})
	}
}

func TestLandInvalidInputHasNoEffects(t *testing.T) {
	for _, input := range [][2]string{{"--no-verify", "chore(merge): fixture"}, {"main", "chore(merge): fixture"}, {"abcdef0", ""}, {"abcdef0", "wip: fixture"}, {"abcdef0", "Merge: fixture"}, {"abcdef0", "Merge branch fixture"}, {"abcdef0", "chore(merge): fixture\nCo-Authored-By: fixture"}, {"abcdef0", "chore(merge): " + strings.Repeat("x", 73)}} {
		_, err := runLand(input[0], input[1], func() error { t.Fatal("invalid input reached admission"); return nil }, func(bool, ...string) (string, error) { t.Fatal("invalid input reached git"); return "", nil })
		if err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
}
