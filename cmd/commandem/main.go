// Commandem CLI entry point.
//
// Verb surface is defined in cobracmd.go (cobra wiring) + per-verb
// files (status.go, verbs.go, chat.go, ...). See CLAUDE.md for the
// full command listing.
//
// Sources live in internal/sources/<name>/ and contribute their own
// data into project.Project. Dispatch actions live in internal/actions/.
// State (ack/snooze) persists to ~/Library/Application Support/commandem/.
package main

import "os"

func main() {
	os.Exit(execute(os.Args[1:]))
}
