// Package sources holds constants shared across the per-source fetchers
// (git, gh, ...) and the cmd-level per-project fan-outs. It is a leaf with
// no commandem imports, so every fan-out can depend on it without creating a
// cycle.
package sources

// FanoutLimit caps how many projects are inspected concurrently in a
// per-project fan-out. Each unit of work is one subprocess or network call
// (git source forks `git status` + walks the working tree; gh source makes
// a GitHub API call), so an UNBOUNDED fan-out over a large registry (~50
// projects) oversubscribes the machine on the very hot path that backs
// every `status` and every `stream` tick. Every fan-out in commandem caps at
// this single value so the bound is tuned in one place rather than as a
// magic 8 copy-pasted across ~10 call sites.
const FanoutLimit = 8
