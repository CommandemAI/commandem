// Polaris CLI entry point.
//
// Subcommands so far:
//
//	polaris status [--json]    Cross-project status. Sources: beacon
//	                           (project registry + attention state) + git
//	                           (per-project branch, ahead/behind, dirty).
//	                           Future sources (gh, claude session state)
//	                           fold in additively. Sources fan out in
//	                           parallel via errgroup.
//
//	polaris open <pattern>     First dispatch verb. Resolves <pattern> against
//	                           beacon's project list and opens the project in
//	                           claude (default), VS Code (--code), or Terminal
//	                           (--terminal).
//
//	polaris ack <pattern>      Mute a project from the attention bucket until
//	                           its underlying state changes (hash mismatch).
//	                           --clear removes an existing ack.
//
//	polaris snooze <pattern>   Defer a project from the attention bucket for a
//	                           duration (default 24h, Go syntax via --for).
//	                           --clear removes an existing snooze.
//
//	polaris log <pattern>      Tail the most recent log file for the matched
//	                           project. --lines N (default 50), --follow for
//	                           live tail.
//
// Sources live in internal/sources/<name>/ and contribute their own
// data into project.Project. Dispatch actions stay inline here until
// a second non-trivial verb beyond open/log forces extraction into
// internal/actions/. State (ack/snooze) stays inline until it grows
// past two maps.
package main

import "os"

func main() {
	os.Exit(execute(os.Args[1:]))
}
