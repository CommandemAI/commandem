# Maintaining the complete feature reference

Mission 646 (`m-cebc0bc3`). Prepared locally on 2026-10-04; publication remains
Mission 645's owner gate. The source review is an evidence boundary, not a claim
that every runtime path, provider or physical device is certified.

## Information architecture

`gallery/docs.html` is the workflow handbook. `gallery/reference.html` is the
offline-searchable feature index. Ten linked chapters explain workspaces/Home,
all project tabs, planning/execution, history/context, Profiles/privacy,
collaboration/extensions, navigation, Settings, source controls/defaults and
visible CLI commands. The glossary distinguishes scopes such as Workspace,
Saved View and workbench. Troubleshooting, capabilities and dated research are
separate linked content, not mixed into a fictitious universal feature promise.

Each explanation names its entry point or related guide, operation/scope and
limits. Conditional controls and unavailable provider capabilities must remain
explicit. Exact labels/defaults belong in the appendix; readers should not need
to understand Swift storage keys to configure the app.

Keep punctuation restrained. Prefer short sentences, commas and colons to
repeated em dashes. Retain exact source labels, quotations and command syntax;
the reference should not paraphrase an app label merely to satisfy a style rule.

## Coverage contract

`scripts/reference_inventory.py` reads only its explicitly selected source
files. Typed registries cover project tabs, Settings sections, named workspaces,
sidebar destinations and keyboard actions; static extraction adds Home widgets,
palette entries, selected control labels and AppStorage initializers. It never
reads runtime preferences, provider account roots, private sessions or user
Saved View names. Dynamic labels and every context-dependent button are not
claimed as fully inventoried. Extend the extractor and tests when adding a new
family of surfaces; do not reduce coverage to make an unexplained drift pass.

`gallery/reference-coverage.json` binds each exact identifier/evidence tuple to
a real `reference-*.html#anchor`. `verify_reference.py` checks set equality,
changed evidence, valid paths, real/unique anchors and index links. An actual
added workspace fixture must fail. Removed/changed declarations, missing targets
and duplicate anchors also have negative controls.

The CLI list is the existing production `commandem man --json` contract consumed
by the app, saved as `gallery/reference-cli.json`. `TestSiteReferenceCLIContract`
compares that snapshot against the actual CLI in isolated test state. Do not run
all indexed commands to validate this list; many mutate state or spend quota.
Do not silently regenerate a changed contract without reviewing its summaries,
feature limits, chapter anchors and search rows.

## Safe update sequence

1. Work in an isolated website workbench and inspect the owning source change.
   Explain the trigger, evidence and mechanism on its Mission.
2. Update the authored feature chapter, coverage tuple/target, static search row
   and any affected guide or capability limitation together. Keep `.html` links
   valid both in source and `dist/`. Never export runtime data into the website.
3. Add any new pages to the explicit `site_content.py` publication inputs and
   update the source sitemap to its deterministic output. Arbitrary repository
   files must not become published pages through globbing.
4. Review changed contracts before updating `docs-review.json`. Its source SHA
   must contain the pinned production contracts; its hashes cover content and
   extraction code. Review expires after 30 days and sooner on changed files.
   Updating a date/hash without review is not freshness.
5. Run `make site-verify`, CLI parity and the opt-in browser gate below. Verify
   real desktop/narrow renders, search matches/type/no-match/clear, file preview
   with networking unavailable and representative light styles. Run Lighthouse;
   automated accessibility does not replace human screen-reader acceptance.
6. Record failures as well as corrections, update the roadmap and commit/land
   one coherent unit. Do not refresh installed app/CLI binaries or study roots
   for website work. Public deployment still requires the owner release gate.

```sh
make site-verify
COMMANDEM_SITE_DOCS_BROWSER=1 go test ./test/e2e \
  -run 'TestSite(Docs|Launch|Reference)' -count=1
go test ./...
go vet ./...
```

Browser evidence belongs in a private temporary directory, not a study archive.
The audit runner uses already cached Lighthouse and never installs dependencies
or contacts a model. Its scores concern the local served build, not live hosting
headers, analytics injection, release artifacts or provider sign-in.
