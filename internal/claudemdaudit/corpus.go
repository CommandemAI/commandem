package claudemdaudit

import "github.com/CommandemAI/commandem/internal/brief"

// Corpus is the labelled precision/recall corpus for the three
// fuzzy-matching heuristics (stale_path, dead_link, contradiction) --
// internal/codescan's Corpus/Case precedent, applied to real CLAUDE.md/
// AGENTS.md content.
//
// PROVENANCE (Mission 840 follow-up, owner request): every Want=false case
// below reproduces a false-positive CLASS actually observed by running
// Audit against every registered project's real CLAUDE.md/AGENTS.md (a
// one-off scan, not checked in) and hand-labelling each candidate finding
// true/false per the criteria stated in each case's Note. 20 genuinely
// distinct projects were reviewed (the ~150 "Commandem-*" workbench
// entries were deduped away first -- they are near-identical git-worktree
// copies of THIS repo's own CLAUDE.md and would otherwise dominate the
// sample with one document counted 150 times). Every real content excerpt
// below is REWRITTEN from the observed pattern with project names, emails,
// and proprietary identifiers replaced -- nothing here is a verbatim copy
// of anyone's actual file (the "scrubbed of identifying data" requirement;
// see the claudemd quality precision note (internal) for the measured numbers this
// corpus produces).
//
// HONEST RESULT, stated up front: across all three categories, ZERO
// organic true positives were found in that real-fleet sample -- every
// real candidate finding was traceable to one of the classes below. The
// Want=true cases in this corpus are therefore DELIBERATE CONSTRUCTIONS
// (a plausible genuine hit, same discipline as internal/codescan's
// synthetic positives), not field-observed ones; they exist so recall is
// measurable and so each category's detection MECHANISM is proven to
// still work at all. The corpus's PRECISION number is the real, field-
// grounded measurement; its RECALL number is a controlled sanity check.
var Corpus = []Case{
	// ===================================================================
	// stale_path -- observed classes (see internal/claudemdaudit's Audit
	// doc comment for the summary; TestClaudemdQualityPrecision measures
	// this corpus at well below the 80% floor, which is why it's
	// Informational).
	// ===================================================================

	{
		Name: "stale_path/positive-genuinely-renamed-file", Category: "stale_path", Want: true,
		Files:   map[string]string{"go.mod": "module example\n"},
		Content: "## Architecture\n\nSee `internal/legacy/oldmodule.go` for the implementation.\n",
		Note:    "a genuine repo-relative file reference that no longer exists -- the construction this whole check exists to catch; synthetic because the real-fleet scan found none naturally.",
	},

	{
		Name: "stale_path/negative-go-symbol-titlecase", Category: "stale_path", Want: false,
		Files:   map[string]string{"go.mod": "module example\n"},
		Content: "## Agent runtime\n\n`AgentRun.Node` carries the origin of a queued run.\n",
		Note:    "Type.Field code-symbol notation, not a path -- observed dozens of times (e.g. real tokens like ChatOpts.Unattended, NSApp.windows).",
	},
	{
		Name: "stale_path/negative-package-symbol-lowercase", Category: "stale_path", Want: false,
		Files:   map[string]string{"go.mod": "module example\n"},
		Content: "## Status pipeline\n\nState transitions go through `rules.Bucket` and `snapshot.Fetch`.\n",
		Note:    "package.Symbol references -- the single largest observed false-positive class (84 of 272 unique real tokens matched this shape alone).",
	},
	{
		Name: "stale_path/negative-method-call", Category: "stale_path", Want: false,
		Files:   map[string]string{"go.mod": "module example\n"},
		Content: "## Pipeline\n\nNormalize the tensor with `.cpu()` before calling `.numpy()`.\n",
		Note:    "a chained method call in example code, not a path (observed in a real ML project's CLAUDE.md).",
	},
	{
		Name: "stale_path/negative-absolute-system-path", Category: "stale_path", Want: false,
		Files:   map[string]string{"go.mod": "module example\n"},
		Content: "## Deployment\n\nThe daemon writes its config to `/etc/myapp/myapp.env` and logs to `/var/lib/myapp/`.\n",
		Note:    "an absolute path describing a PRODUCTION server location, not anything meant to exist in the repo checkout.",
	},
	{
		Name: "stale_path/negative-api-route", Category: "stale_path", Want: false,
		Files:   map[string]string{"go.mod": "module example\n"},
		Content: "## API\n\nThe scheduler endpoint is `/api/admin/jobs/{id}/run`.\n",
		Note:    "an HTTP route, not a filesystem path -- shares the path-candidate shape (slash, no leading dot in the first segment) by coincidence.",
	},
	{
		Name: "stale_path/negative-glob-brace-expansion", Category: "stale_path", Want: false,
		Files:   map[string]string{"go.mod": "module example\n"},
		Content: "## Workspace layout\n\nCrates live under `crates/{api,worker,cli}`.\n",
		Note:    "a shell brace-expansion glob representing MULTIPLE real paths at once, not a literal one (the `*` exclusion in isPathCandidate doesn't cover `{}`).",
	},
	{
		Name: "stale_path/negative-bare-extension", Category: "stale_path", Want: false,
		Files:   map[string]string{"go.mod": "module example\n"},
		Content: "## Frontend\n\nComponent stories live alongside each `.jsx` file as a matching `.stories.jsx`.\n",
		Note:    "a file-TYPE mention, not a specific filename.",
	},
	{
		Name: "stale_path/negative-email-domain", Category: "stale_path", Want: false,
		Files:   map[string]string{"go.mod": "module example\n"},
		Content: "## Contacts\n\nOps alerts page `oncall@example.com`; the status page is `status.example.com`.\n",
		Note:    "an email address / domain, not a path -- contains a dot but is never meant to resolve on disk.",
	},
	{
		Name: "stale_path/negative-github-slug", Category: "stale_path", Want: false,
		Files:   map[string]string{"go.mod": "module example\n"},
		Content: "## Repo\n\nUse `gh` CLI for GitHub operations -- the repo is `example-org/example-repo` (private).\n",
		Note:    "an owner/repo GitHub slug, not a filesystem path.",
	},
	{
		Name: "stale_path/negative-bare-filename-missing-directory-prefix", Category: "stale_path", Want: false,
		Files:   map[string]string{"cmd/app/handlers.go": "package app\n"},
		Content: "## Dispatch\n\nThe cobra wiring lives in `cmd/app/`; see `handlers.go` for the verb table.\n",
		Note:    "the file genuinely exists, just not at repo root -- the surrounding prose (`cmd/app/`) establishes the directory, but the checker resolves each backtick span independently and can't carry that context. Observed repeatedly (e.g. real CLAUDE.md text naming `chat.go`/`golden_test.go` bare after already saying 'in cmd/commandem/').",
	},
	{
		Name: "stale_path/negative-expected-absent-build-artifact", Category: "stale_path", Want: false,
		Files:   map[string]string{"go.mod": "module example\n"},
		Content: "## Build\n\n`./build.sh release` produces `MyApp.app`, ad-hoc codesigned.\n",
		Note:    "a build OUTPUT the author correctly expects to not exist in a fresh checkout -- flagging it as stale is backwards.",
	},
	{
		Name: "stale_path/negative-go-import-no-dot-first-segment", Category: "stale_path", Want: false,
		Files:   map[string]string{"go.mod": "module example\n"},
		Content: "## Dependencies\n\nUses stdlib `encoding/json` and `golang.org/x/sync/errgroup`'s shorthand `x/sync`.\n",
		Note:    "a Go import path whose first segment has no dot (encoding/json, x/sync) slips past the external-import-path exclusion, which only checks for a dot in the first path segment (it correctly excludes golang.org/x/sync but not its own shorthand mention x/sync).",
	},
	{
		Name: "stale_path/negative-formula-or-ellipsis", Category: "stale_path", Want: false,
		Files:   map[string]string{"go.mod": "module example\n"},
		Content: "## Cache\n\nThe ideal hit rate is `(T-1)/(T+1)`; see `...` in the config for the rest.\n",
		Note:    "a math expression and a literal ellipsis -- neither is a path, but both contain '.' characters that satisfy isPathCandidate's dot check.",
	},

	// ===================================================================
	// dead_link
	// ===================================================================

	{
		Name: "dead_link/positive-genuinely-dead-link", Category: "dead_link", Want: true,
		Files:   map[string]string{"go.mod": "module example\n"},
		Content: "## Design\n\nSee [the design doc](docs/DESIGN.md) for background.\n",
		Note:    "a genuine markdown link to a file that was never created -- real doc rot, the construction this check exists to catch.",
	},
	{
		Name: "dead_link/negative-link-to-existing-file", Category: "dead_link", Want: false,
		Files:   map[string]string{"docs/ARCHITECTURE.md": "# Architecture\n"},
		Content: "## Architecture\n\nSee [the architecture doc](docs/ARCHITECTURE.md).\n",
		Note:    "control: the target exists, must not fire.",
	},
	{
		Name: "dead_link/negative-worktree-depth", Category: "dead_link", Want: false,
		Files: map[string]string{
			"Code/sibling-project/README.md": "# Sibling\n",
		},
		AuditDir: "Code/worktrees/agent-x",
		Content:  "Sibling project: [sibling-project](../sibling-project/).\n",
		Note:     "REAL, repeatedly observed class: a relative link correct from the project's PRIMARY checkout (one directory up) reads as dead when the SAME content is graded from a `commandem workbench` git-worktree copy living one level deeper -- an artifact of where the scan runs from, not a content defect. Observed identically across every Commandem workbench's copy of this repo's own CLAUDE.md (a `../beacon/` sibling-project link).",
	},

	// ===================================================================
	// contradiction
	// ===================================================================

	{
		Name: "contradiction/positive-explicit-opposite-instruction", Category: "contradiction", Want: true,
		Content: "## Workflow tips\n\nIf you need to set work aside quickly, run `git stash` and restore it when you are ready.\n\n" +
			managedBlock("Never run `git stash` in a workbench: stashes are shared across every worktree of the repository and a pop can apply another lane's changes."),
		Note: "prose genuinely instructs the action the managed directive forbids -- a real conflict a human should resolve.",
	},
	{
		Name: "contradiction/negative-describes-compliance-not-violation", Category: "contradiction", Want: false,
		Content: "## Identity\n\nAuthor identity for this repo is set in local git config as the GitHub noreply address.\n\n" +
			managedBlock("Commit with a GitHub noreply email, never a personal address."),
		Note: "real class: the prose DESCRIBES following the rule (a noreply address is already in use), not breaking it -- the overlap heuristic can't tell description-of-compliance from violation.",
	},
	{
		Name: "contradiction/negative-common-word-coincidence", Category: "contradiction", Want: false,
		Content: "## Training\n\nOnly one GPU should run a training job at a time to limit memory pressure.\n\n" +
			managedBlock("A check that can only ever produce one outcome validates nothing -- a gate never seen red is not known to work."),
		Note: "real class: shares only generic words (\"only\", \"one\") with a directive about an entirely unrelated topic (experiment validation vs. GPU scheduling) -- a false semantic match from common vocabulary, not real content overlap.",
	},
	{
		Name: "contradiction/negative-code-fence-comment-line", Category: "contradiction", Want: false,
		Content: "```bash\ncommandem brief --mirrors  # every brief run syncs the mirrors\n```\n\n" +
			managedBlock("Never run `git stash` in a workbench: stashes are shared across every worktree of the repository and a pop can apply another lane's changes."),
		Note: "real class: sentence-splitting treats every NEWLINE as a boundary, so a shell comment line inside a fenced code block becomes its own candidate \"sentence\" and can coincidentally share 2+ words (here: \"every\"/\"run\") with an unrelated directive -- a code comment is not a semantic assertion that can contradict anything.",
	},
	{
		Name: "contradiction/negative-unrelated-mention", Category: "contradiction", Want: false,
		Content: "## Notes\n\nA stash of lesson notes from past incidents lives under memory/ for later reference.\n\n" +
			managedBlock("Never run `git stash` in a workbench: stashes are shared across every worktree of the repository and a pop can apply another lane's changes."),
		Note: "control: shares only one word (\"stash\") with the directive -- below the >=2-word overlap floor, confirming the floor itself isn't the whole problem (the remaining cases show it is still far too permissive on real prose).",
	},
}

// managedBlock wraps directives text in commandem's real managed-block
// markers (brief.StartMarker/EndMarker), the same shape `commandem brief`
// writes, so contradiction cases exercise the real managed-block parser.
func managedBlock(directives string) string {
	return brief.StartMarker + "\n" +
		"<!-- Managed by `commandem brief`. Do not edit between these markers. -->\n\n" +
		"### Standing directives\n\n" + directives + "\n\n" +
		brief.EndMarker
}
