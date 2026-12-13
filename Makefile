# Stamped build: injects `git describe` so the binary self-reports an
# honest version without a hand-maintained constant. Plain
# `go install ./cmd/commandem` still works — it falls back to Go
# build-info (module version when installed by tag, else dev+commit).
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -ldflags "-X main.version=$(VERSION)"

# Install destination: GOBIN if set, else GOPATH/bin (where a plain
# `go install` would land it), so `make install` stays a drop-in.
GOBINDIR := $(shell ./scripts/go-toolchain.sh env GOBIN)
ifeq ($(GOBINDIR),)
GOBINDIR := $(shell ./scripts/go-toolchain.sh env GOPATH)/bin
endif

.PHONY: beta-tree beta-tree-test beta-package update-path-test update-path-test-vm verify-package release-script-test package notarize dmg package-cli notarize-cli test-package-cli appcast build install install-native universal install-sweep setup-signing signing-test native-hold native-release native-hold-status verify-architectures test test-race e2e menubar-test menubar-relaunch-test swift-test-full swift-test-rerun-failed test-go-recorded menubar-chat-test verify-install ios-test ios-test-sim ios-snapshots ios-store-screenshots ios-store-screenshots-test snapshot-hashes-test ios-device-status ios-device-build ios-device-test ios-device-install ios-device-launch ios-device-approval-check ios-device-screenshot vet fmt lint coverage vulncheck golangci ci-local cross-check hooks man recipes-index gallery site-verify docs-freshness snapshots live-snapshots live-snapshots-vm swift-test-batch-vm soak-vm packaged-install-check-vm your-day your-day-control soak harness-mutants cli-docs docs-a11y docs-a11y-voiceover-check vocab-recognition android-test android-release android-release-test play-screenshots play-screenshots-test generate-contract-schema generate-contract-ts generate-contract-kotlin generate-contract-cs generate-contract-swift-news check-contract-clients generate-clients web-client-build web-client-test web-client-typecheck push-relay-test

# Host guards (owner directive 2026-11-28, evidence 2026-12-02). A host `make swift-test-batch`
# left an xctest process presented as "Commandem" frontmost on the owner's desktop, and
# `make update-path-test` launched its throwaway app on the host. Targets that run the whole
# ordinary Swift cohort, or launch an app, refuse here at parse time (so `make -n` shows it
# too) unless this is the Tart guest (COMMANDEM_IN_VM=1) or the owner sets the documented
# override: COMMANDEM_ALLOW_HOST_SWIFT_BATCH=1 (whole cohort) / COMMANDEM_ALLOW_HOST_APP_LAUNCH=1
# (update-path-test). Focused `swift test --filter` and `make snapshots` are not guarded.
ifneq ($(COMMANDEM_IN_VM),1)
ifneq ($(COMMANDEM_ALLOW_HOST_SWIFT_BATCH),1)
ifneq ($(filter swift-test-batch swift-test-full swift-test-full-awake menubar-test,$(MAKECMDGOALS)),)
$(error commandem: REFUSED on the host: the whole ordinary Swift cohort can leave an xctest process frontmost on the owner's desktop. Use: make swift-test-batch-vm (Tart VM). Focused: ./menubar/swiftpm.sh test --filter X. The owner can override with COMMANDEM_ALLOW_HOST_SWIFT_BATCH=1)
endif
endif
ifneq ($(COMMANDEM_ALLOW_HOST_APP_LAUNCH),1)
ifneq ($(filter update-path-test,$(MAKECMDGOALS)),)
$(error commandem: REFUSED on the host: update-path-test launches its throwaway app on the owner's desktop. Use: make update-path-test-vm (Tart VM). The owner can override with COMMANDEM_ALLOW_HOST_APP_LAUNCH=1)
endif
endif
endif

# Release packaging (docs/dev-workflow.md "Packaging a release"). `package`
# embeds a universal commandem into a copy of the built app, signs it with the
# hardened runtime and writes a versioned zip plus SHA-256. Both notarization
# targets require COMMANDEM_NOTARIZE_APPROVED=1 before uploading an archive.
# Pass PACKAGE_ARGS=--dry-run to print app packaging commands.
package:
	scripts/package-app.sh $(PACKAGE_ARGS)

# Reuse the staged app helper. CLI_PACKAGE_ARGS must identify the release commit.
package-cli:
	scripts/package-cli.sh $(CLI_PACKAGE_ARGS)

# Pass CLI_NOTARIZE_ARGS='--zip PATH --dry-run' to preview the submission.
notarize-cli:
	scripts/notarize-cli.sh $(CLI_NOTARIZE_ARGS)

test-package-cli:
	python3 -m unittest scripts.test_package_cli

# Build, package (Developer ID if present, else ad-hoc with a loud warning) and
# verify an UNNOTARIZED beta package. Never contacts Apple or installs.
# Curated tester tree: fresh single-commit repo outside this checkout, allow-list
# release/public-tree.allow, then build/vet/redact/swift-resolve inside it.
# Local only; never pushes or publishes. TREE=/tmp/dir, SWIFT=skip|resolve|build.
TREE ?= /tmp/commandem-beta-tree
SWIFT ?= resolve
beta-tree:
	python3 scripts/release_public.py --allow release/public-tree.allow --stage $(TREE) --verify --swift $(SWIFT)

# Prove the export itself: stage into a temp dir, then build, vet, run the Go
# suite and the Swift tests INSIDE it. Slow; run before every publish.
# BETA_TEST_ARGS=--skip-swift|--keep, HEAVY=<slot wrapper>.
beta-tree-test:
	scripts/beta-tree-test.sh $(BETA_TEST_ARGS)

beta-package:
	scripts/beta-package.sh $(BETA_ARGS)

# Release mode (default) needs ZIP-based args and FAILS unless notarized and
# stapled: make verify-package VERIFY_ARGS="--zip path/Commandem-X-macos-arm64.zip".
# Dry run before notarizing: VERIFY_ARGS="--pre-notarization".
verify-package:
	scripts/verify-package.sh $(VERIFY_ARGS)

notarize:
	scripts/package-app.sh --notarize $(PACKAGE_ARGS)

# The release disk image (Commandem.app + an /Applications link), built from the
# staged app after `make notarize`, signed with the same identity, shipped beside
# the ZIP. DMG_ARGS=--dry-run builds and signs ad-hoc and prints the notarization
# steps without calling Apple; DMG_ARGS=--notarize needs
# COMMANDEM_NOTARIZE_APPROVED=1 and COMMANDEM_NOTARY_PROFILE. Sparkle keeps the ZIP.
dmg:
	scripts/make-dmg.sh $(DMG_ARGS)

# The release script tests (packaging, verify-package, version/build number, the
# beta feed, the public export, the appcast). They stub every Apple and network
# tool, so this never signs, notarizes or uploads. Part of `ci-local`.
release-script-test:
	@python3 scripts/test_package_app.py
	@python3 scripts/test_make_dmg.py
	@python3 -m unittest scripts.test_package_cli
	@python3 scripts/test_verify_package.py
	@python3 scripts/test_release_version.py
	@python3 scripts/test_windows_version.py
	@python3 scripts/test_beta_package_feed.py
	@python3 scripts/test_release_public.py
	@scripts/land-test.sh
	@python3 -m unittest scripts.test_android_release

# Sparkle appcast for the archives in menubar/.build/appcast (copy each notarised zip there; run after
# notarize). Signs with the Keychain EdDSA key; uploads nothing.
# `make appcast APPCAST_ARGS=--dry-run` prints the command and runs none.
appcast:
	scripts/make-appcast.sh $(APPCAST_ARGS)

# Local proof of the Sparkle update chain (A updates itself to B from a feed on
# 127.0.0.1; a wrongly signed B is rejected). Needs a built app; publishes nothing.
update-path-test:
	scripts/update-path-test.sh $(UPDATE_PATH_ARGS)

# `make update-path-test-vm [APP=path/to/Commandem.app]`: the same positive/negative check
# inside the Tart VM, headless (the host form above refuses). The good feed is signed with a
# throwaway key (the guest has no keychain), so it proves the update chain, not the real key.
update-path-test-vm:
	./scripts/update-path-test-vm.sh $(APP)

# Fast native single-arch build for local iteration. Build separately because
# Go refuses to overwrite a universal Mach-O produced by the install path.
# Replace the prior executable only after a successful build.
build:
	@build_tmp=$$(mktemp -d .commandem-build.XXXXXX) || exit $$?; \
	trap 'rm -rf "$$build_tmp"' EXIT; \
	CGO_ENABLED=0 ./scripts/go-toolchain.sh build $(LDFLAGS) -o "$$build_tmp/commandem" ./cmd/commandem && \
	CGO_ENABLED=0 ./scripts/go-toolchain.sh build -o "$$build_tmp/commandem-server" ./cmd/commandem-server && \
	mv "$$build_tmp/commandem" ./commandem && \
	mv "$$build_tmp/commandem-server" ./commandem-server

# CI-free local Linux release. nFPM runs on the build host.
LINUX_OUT ?= dist/linux
LINUX_VERSION ?= 0.0.0
NFPM ?= nfpm

.PHONY: linux-build linux-packages test-linux-packages
linux-build:
	@set -eu; for arch in amd64 arm64; do \
		out="$(LINUX_OUT)/$$arch"; \
		mkdir -p "$$out"; \
		CGO_ENABLED=0 GOOS=linux GOARCH=$$arch ./scripts/go-toolchain.sh build $(LDFLAGS) -trimpath -o "$$out/commandem" ./cmd/commandem; \
		CGO_ENABLED=0 GOOS=linux GOARCH=$$arch ./scripts/go-toolchain.sh build -trimpath -o "$$out/commandem-server" ./cmd/commandem-server; \
	done

linux-packages: linux-build
	NFPM="$(NFPM)" sh packaging/linux/package.sh "$(LINUX_OUT)" "$(LINUX_VERSION)"

test-linux-packages:
	sh packaging/linux/check.sh

# Generate the groff man page (man/commandem.1) from the live command tree.
# Packagers install it into a $MANPATH/man1 directory.
man: build
	@mkdir -p man
	./commandem man man/commandem.1

# Generate the public recipe-gallery index (dist/recipes.json) from the
# shipped builtin library. This is the data contract a static searchable
# gallery consumes (see docs/recipe-gallery.md). dist/ is gitignored --
# the gallery build (or CI, if we ever add it) regenerates it from source.
recipes-index: build
	@mkdir -p dist
	./commandem recipe export --json > dist/recipes.json
	./commandem plugins official --json > dist/official-plugins.json
	@echo "wrote dist/recipes.json ($$(./commandem recipe export --json | python3 -c 'import json,sys;print(json.load(sys.stdin)["count"])') recipes)"

# Build the self-contained recipe gallery (dist/index.html, dist/gallery.html)
# by inlining the PRF bundle into the gallery/*.html
# templates -- single static files, no server, no framework, no external deps
# (they dogfood the recipes' own quality bar). Open them directly, or host them
# (+ dist/recipes.json for the fetch fallback). See docs/recipe-gallery.md.
gallery: recipes-index
	@python3 scripts/build-gallery.py
	@echo "open dist/index.html   # landing -> gallery.html"

# Prove the release-facing pages, deployment contracts, and local references
# are intact. Browser/Lighthouse checks remain an explicit deployment gate.
site-verify: gallery
	@python3 scripts/test_verify_site.py
	@python3 scripts/test_verify_docs_freshness.py
	@python3 scripts/test_verify_site_package.py
	@python3 scripts/test_clickwindow.py
	@python3 scripts/test_site_content.py
	@python3 scripts/test_site_live_variant.py
	@python3 scripts/verify-site.py
	@python3 scripts/verify_site_package.py
	@python3 scripts/verify_docs_freshness.py

# Handbook freshness alone, no gallery build: the pinned contracts (verbs, CLI
# reference, vocab-bearing sources, build scripts) still hash to what the
# handbook review recorded. A release gate, never a hook: re-pinning needs a
# human review of each changed contract (docs/reference-maintenance.md).
docs-freshness:
	@python3 scripts/test_verify_docs_freshness.py
	@python3 scripts/verify_docs_freshness.py

# Scripted handbook acceptance (Mission 637 task 5): a real headless Chrome
# proves a reader can FIND the right guide for a common task through the docs
# search, that every control is keyboard reachable with a visible focus ring,
# and that each page carries the semantics assistive technology relies on
# (one h1, unbroken heading outline, named landmarks, alt text, descriptive
# link text). A self-test plants defects first, so the gate is known to go red.
# NOT a live screen-reader or human usability study -- that acceptance is
# separate and still open. Needs Google Chrome; an explicit deployment gate.
docs-a11y: gallery
	@d=$$(mktemp -d /tmp/commandem-docs-a11y.XXXXXX) && node scripts/check_docs_findability.cjs "$$d"

# Live screen-reader (VoiceOver) announcement acceptance (Mission 637 Task 5
# remainder). docs-a11y above proves the DOM/ARIA BEHAVE correctly; this
# drives the REAL VoiceOver engine via its own AppleScript dictionary and
# asserts what it actually SAYS. Safe to call with no arguments: it only
# inspects the dictionary + permission state, never launches VoiceOver or
# touches audio. The live capture is a SEPARATE opt-in (see the script's own
# header) -- it mutes volume and briefly takes over a Safari window, so it is
# never run as part of this target or any other `make` target.
docs-a11y-voiceover-check:
	@node scripts/check_docs_voiceover.cjs

# Scripted product-vocabulary recognition + task-finding acceptance (Mission
# 532 task 3): proves the Command + Proof vocabulary (Fleet, Mission,
# Campaign, Dispatch, Matrix, Gate, Receipt, Replay, ...) is recognizable and
# task-findable in plain English against the REAL website, docs, and CLI help
# -- the CLI-help half renders live from the cobra tree via `commandem man
# --markdown`, never a hand-copied sample, so it cannot drift from the binary
# under test. A self-test plants a defect in each gate first, so every gate is
# known to be able to go red; one negative control proves non-vacuity. NOT a
# substitute for a human five-second recognition study -- that acceptance is
# separate and still open (see the script's HONEST BOUNDARY header).
vocab-recognition: build gallery
	@d=$$(mktemp -d /tmp/commandem-vocab-recognition.XXXXXX) && \
	./commandem man --markdown "$$d/cli-reference.md" && \
	node scripts/check_vocab_recognition.cjs "$$d" "$$d/cli-reference.md"

# Shared by `universal` (plain `make install`, for distribution) AND
# `install-native` (the git-hook-only single-arch install, see below):
# refuse to install from a linked worktree (a `commandem workbench`). Its
# tree can be AHEAD of main with unreviewed work, and unlike the hooks
# (which install only from main HEAD after a land, scripts/git-hooks/
# post-merge), a hand-run `make install` here had no such check -- one
# did run from a workbench commit and silently reverted 3 fixes already
# on main, because the recipe's own last-installed-sha bookkeeping then
# recorded the workbench's SHA as "last installed", blocking the next
# real main install as stale (is_stale in scripts/git-hooks/post-commit).
# Refused by default; COMMANDEM_INSTALL_FROM_WORKTREE=1 is the named,
# logged override for a deliberate workbench-local smoke install.
define WORKTREE_GUARD
	@git_dir="$$(git rev-parse --path-format=absolute --git-dir 2>/dev/null)"; common_dir="$$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null)"; \
	if [ -n "$$git_dir" ] && [ -n "$$common_dir" ] && [ "$$git_dir" != "$$common_dir" ]; then \
		if [ -n "$(COMMANDEM_INSTALL_FROM_WORKTREE)" ]; then \
			echo "make $@: installing from a linked worktree ($$(pwd)) -- COMMANDEM_INSTALL_FROM_WORKTREE=1 set, proceeding deliberately." >&2; \
		else \
			echo "make $@: refusing to install from a linked worktree ($$(pwd))." >&2; \
			echo "make $@: install only from the primary checkout's main HEAD (see CLAUDE.md 'Install only from main HEAD')." >&2; \
			echo "make $@: set COMMANDEM_INSTALL_FROM_WORKTREE=1 to override deliberately." >&2; \
			exit 1; \
		fi; \
	fi
endef

# `make install` builds a UNIVERSAL (arm64 + x86_64) binary. A stock
# `go install` follows the Go *toolchain's* arch — if Go itself is the
# Intel build (common: a Homebrew/installer Go under Rosetta on Apple
# Silicon), it emits an Intel-only `commandem`. macOS then runs that
# under Rosetta and shows the "Intel app, support ending" deprecation
# warning. A universal binary runs natively on Apple Silicon (no
# Rosetta, no warning) and still runs on Intel Macs. commandem is pure
# Go stdlib (CGO off), so cross-compiling both slices is clean.
#
# `make install` STAYS UNIVERSAL -- this is the distribution build (a
# fresh machine's own arch is unknown in advance, and `make verify-
# install`/`verify-architectures` check against a universal install). The
# git-hook commit path (scripts/git-hooks/post-commit, post-merge) does
# NOT call this target: it calls `install-native` below, a single-arch
# build for the committer's OWN machine, because the amd64 slice is pure
# overhead on every local commit a native-arch Mac makes (see
# install-native's comment for the measured cost). A hand-run `make
# install` is unaffected either way.
install: universal
# Resolve the module/caller's preferred compiler before the receipt helper
# pins local execution; otherwise an older PATH launcher silently wins.
universal:
	$(call WORKTREE_GUARD)
	@go_root="$$(./scripts/go-toolchain.sh env GOROOT)" || exit $$?; \
	if [ -z "$$go_root" ] || [ ! -x "$$go_root/bin/go" ]; then \
		echo "make $@: selected Go toolchain root/executable is unavailable" >&2; exit 1; \
	fi; \
	GOTOOLCHAIN=local PATH="$$go_root/bin:$$PATH" python3 scripts/cli-install-receipt.py install-universal --repo "$(CURDIR)" --destination "$(GOBINDIR)/commandem"

# `make install-native` -- single-native-arch (`go env GOARCH`) install,
# for the git-hook commit path ONLY (scripts/git-hooks/post-commit and
# post-merge point at this target, not `install`/`universal`). `make
# install` STAYS UNIVERSAL above; this is an ADDITIVE target, never a
# replacement, so `make verify-install` (which gates a universal `make
# install` + the packaged menubar app) is unaffected.
#
# Trigger/evidence (2026-10-20 audit, load ~40 so the absolute numbers
# are inflated -- see the commit introducing this target for a load-aware
# re-measure): the amd64 cross-compile slice alone -- the half of
# `universal` a native arm64 Mac never runs -- cost ~7s warm / ~19s cold
# on top of the native build, paid SYNCHRONOUSLY on every Go-touching
# commit by post-commit/post-merge. The only local consumer of
# ~/go/bin/commandem is this Mac's own menubar app, which execs the
# native slice either way; the amd64 slice exists for DISTRIBUTION (an
# Intel Mac, or a Rosetta-hosted Go toolchain producing an Intel-only
# binary), not for a native machine's own commits.
#
# Same version ldflags stamp as `universal`, and the same build-to-a-
# scratch-file-then-replace-only-on-success behavior (`go build -o <tmp>
# && mv <tmp> <dest>` -- the single-arch analog of universal's build-to-
# /tmp-then-lipo-into-place: either half failing leaves the installed
# binary untouched), and the same linked-worktree refusal as `universal`.
install-native:
	$(call WORKTREE_GUARD)
	@go_root="$$(./scripts/go-toolchain.sh env GOROOT)" || exit $$?; \
	if [ -z "$$go_root" ] || [ ! -x "$$go_root/bin/go" ]; then \
		echo "make $@: selected Go toolchain root/executable is unavailable" >&2; exit 1; \
	fi; \
	go_arch="$$(./scripts/go-toolchain.sh env GOARCH)" || exit $$?; \
	GOARCH="$$go_arch" GOTOOLCHAIN=local PATH="$$go_root/bin:$$PATH" python3 scripts/cli-install-receipt.py install-native --repo "$(CURDIR)" --destination "$(GOBINDIR)/commandem"

setup-signing:
	./menubar/setup-signing.sh

signing-test:
	./menubar/test-signing.sh

# Pause/resume the native (Swift/menubar) build slot -- see
# scripts/git-hooks/native-hold.sh for the full contract. Use before a native
# gate (a full Swift test suite, a signing dry-run) that an unrelated
# commit's auto-install could otherwise race.
native-hold:
	@./scripts/git-hooks/native-hold.sh set "$(HOLDER)"

native-release:
	@./scripts/git-hooks/native-hold.sh release

native-hold-status:
	@./scripts/git-hooks/native-hold.sh status

# Research helper is opt-in, but an old local copy must not remain Intel-only.
install-sweep:
	@build_tmp=$$(mktemp -d /tmp/commandem-sweep-build.XXXXXX) || exit $$?; \
	trap 'rm -rf "$$build_tmp"' EXIT; \
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o "$$build_tmp/arm64" ./cmd/sweep && \
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -o "$$build_tmp/amd64" ./cmd/sweep && \
	lipo -create -output "$$build_tmp/commandem-sweep" "$$build_tmp/arm64" "$$build_tmp/amd64" && \
	python3 scripts/verify-architectures.py "$$build_tmp/commandem-sweep" && \
	mkdir -p "$(GOBINDIR)" && \
	install -m 0755 "$$build_tmp/commandem-sweep" "$(GOBINDIR)/commandem-sweep"

verify-architectures:
	python3 scripts/verify-architectures.py --helpers "$(GOBINDIR)" /Applications/Commandem.app "$(GOBINDIR)/commandem"

# --serial-split: the pre-push suite's shape, real-screen terminal tests in a
# -p 1 step after the parallel packages (Mission m-df0336ef).
test:
	scripts/git-hooks/go-test-capped.sh --serial-split
# The pre-commit hook runs `go test` WITHOUT -race (it would slow every
# commit and needs CGO). Run this before touching concurrency-sensitive
# code (the chat proxy, the stores, the runner) so a data-race regression
# is caught locally, not in production.
test-race:
	CGO_ENABLED=1 scripts/git-hooks/go-test-capped.sh -race ./...
# End-to-end: build the REAL binary and drive actual `commandem <verb>`
# commands in an isolated HOME, asserting on stdout/exit code (test/e2e).
# Runs as part of `make test` too (it's under ./...); this target is the
# focused, verbose way to run just the blackbox checks before a release.
e2e:
	scripts/git-hooks/go-test-capped.sh -v -count=1 ./test/e2e/
menubar-test:
	$(MAKE) swift-test-batch
# Complete native qualification is swift-test-batch: ordinary tests and the
# mandatory renderer run as separate sequential cohorts, once each. A failed
# ordinary cohort does not suppress the renderer. swift-test-full deliberately
# excludes SnapshotTests and cannot alone record complete-suite success.
# menubar-test remains the complete-batch alias for existing callers.
# Keep this hermetic process cohort separate: other native tests retain shared
# registry state. The account-using zero-turn Claude probe is not selected.
# This cohort launches the app (LiveChatRelaunchRuntimeTests), so it refuses on the
# host (owner directive 2026-11-28: nothing that launches the app runs on the owner's
# desktop). Run it with `make swift-test-batch-vm`; the guest sets COMMANDEM_IN_VM=1.
menubar-relaunch-test:
	@if [ "$$COMMANDEM_IN_VM" != 1 ]; then \
		echo "commandem: menubar-relaunch-test REFUSED on the host: it launches the app. Use: make swift-test-batch-vm (runs it in the Tart VM)." >&2; \
		exit 1; \
	fi
	python3 scripts/test-live-relaunch.py
# Host side of the batch: the relaunch cohort is skipped, loudly, and never counted.
menubar-relaunch-host-notice:
	@if [ "$$COMMANDEM_IN_VM" = 1 ]; then $(MAKE) menubar-relaunch-test; \
	else echo "swift-test-batch: relaunch cohort NOT RUN on the host (it launches the app); run make swift-test-batch-vm for it" >&2; fi
swift-test-full:
	python3 scripts/native-qualification/with-awake-display.py -- $(MAKE) swift-test-full-awake
swift-test-full-awake:
	cd menubar && ./swiftpm.sh test --jobs 2 --skip '(^|\.)SnapshotTests/'
	$(MAKE) menubar-relaunch-host-notice
	COMMANDEM_E2E_SWIFT=1 scripts/git-hooks/go-test-capped.sh -count=1 -run '^TestSwiftTestFocusedDiscriminationControl$$' ./test/e2e
snapshot-test:
	python3 scripts/native-qualification/with-awake-display.py -- $(MAKE) snapshot-test-awake
snapshot-test-awake:
	cd menubar && ./swiftpm.sh test --jobs 2 --filter '(^|\.)SnapshotTests/'
# Explicit recipe, not parallel prerequisites: even make -j runs both in order.
swift-test-batch:
	@full_status=0; snapshot_status=0; \
	$(MAKE) swift-test-full || full_status=$$?; \
	$(MAKE) snapshot-test || snapshot_status=$$?; \
	printf 'swift-test-batch: full=%s snapshot=%s\n' "$$full_status" "$$snapshot_status"; \
	if [ "$$full_status" -eq 0 ] && [ "$$snapshot_status" -eq 0 ]; then \
		if [ "$$COMMANDEM_IN_VM" = 1 ]; then scripts/git-hooks/tested-tree.sh record swift-full || true; \
		else echo "swift-test-batch: relaunch cohort did not run on the host, so no complete-suite memo is recorded; make swift-test-batch-vm records it"; fi; \
	else exit 1; fi
.PHONY: menubar-relaunch-host-notice soak-refuse-host swift-test-batch snapshot-test swift-test-full-awake snapshot-test-awake
# Re-run only the XCTest classes that failed in a previous full run:
#   make swift-test-rerun-failed LOG=/tmp/batchN-swift.log
# Triage only. The batch still ends with ONE complete `make swift-test-batch` on
# the final tree.
swift-test-rerun-failed:
	@test -n "$(LOG)" || { echo "usage: make swift-test-rerun-failed LOG=<previous full-run log>"; exit 2; }
	scripts/swift-rerun-failed.sh "$(LOG)"
# Full Go suite for a merge batch, then record the pass by tree hash so the
# pre-push hook can skip an identical, clean tree (scripts/git-hooks/
# tested-tree.sh). Not recorded when the suite fails or the tree is dirty.
# COMMANDEM_GO_TESTS_ON=linux-host runs the Linux-safe packages on the AWS Linux
# test host and the macOS-only ones here, in parallel (scripts/linux-runner/
# hybrid-go-test.sh). Both halves are the full scope, so a pass records suite
# go for the same tree hash, with runner=linux-host+mac in the receipt.
test-go-recorded:
	scripts/git-hooks/go-test-capped.sh --serial-split
	-COMMANDEM_TESTED_TREE_RUNNER=$(if $(filter linux-host,$(COMMANDEM_GO_TESTS_ON)),linux-host+mac,) scripts/git-hooks/tested-tree.sh record go
# verify-install (395.5): prove the DELIVERED artifacts match what was built
# and tested -- the check every provider-campaign session ran by hand, made
# repeatable. Fails if: the installed app's executable differs from the
# packaged build, the bundle fails deep/strict codesign verification, or the
# CLI's producer receipt, build metadata or selected Go/embed inputs disagree. Run AFTER
# `make install && ./menubar/build.sh release install`.
verify-install: verify-architectures
	python3 scripts/verify-app-producer.py --repo "$(CURDIR)" --installed-app /Applications/Commandem.app
	python3 scripts/cli-install-receipt.py verify --repo "$(CURDIR)" --destination "$(GOBINDIR)/commandem"

# Exercise the actual desktop transport and Go chat proxy with a fixture vendor
# executable. Building the CLI here prevents accidentally testing stale logic.
menubar-chat-test: build
	cd menubar && COMMANDEM_TEST_CHAT_CLI="$(CURDIR)/commandem" ./swiftpm.sh test --filter CodexModelSwitchIntegrationTests
# iOS unit tests: regenerate the Xcode project from project.yml, then run the
# PolarisTests bundle on the installed simulator runtime. Same tier as
# `make snapshots` -- dev-run, deliberately NOT in pre-commit (xcodebuild
# takes minutes; the hook budget is seconds). Doctrine: a new iOS view/model
# gets a test case here, like a new verb gets an e2e case.
# Default lane: the SwiftPM harness (ios/Package.swift) runs the logic tests
# in seconds on the Mac -- this Xcode has no iOS platform components, so
# xcodebuild offers no iOS destinations until ~8 GB is downloaded. Once the
# platform is installed, `make ios-test-sim` runs the SAME Tests/ files under
# a real simulator via the xcodegen PolarisTests target.
ios-test:
	cd ios && /usr/bin/xcrun --toolchain XcodeDefault swift test
IOS_SIM ?= platform=iOS Simulator,name=iPhone 16,OS=18.2
ios-test-sim:
	./scripts/ios_device.py generate
	cd ios && xcodebuild test -project Commandem.xcodeproj -scheme Commandem \
		-destination '$(IOS_SIM)' -derivedDataPath build \
		CODE_SIGNING_ALLOWED=NO -quiet
# iOS visual snapshots: every main screen (Needs you, Chats, Fleet, Bridge, a
# project page with Plan, Queue, Review, Diff) from demo data, dark and light,
# iPhone and iPad, to ios/.snapshots/*.png. Headless simulators only, with a
# frontmost-app guard; see docs/testing.md. IOS_SNAPSHOT_BREAK=<screen> is the
# planted control and must make this fail.
ios-snapshots:
	commandem slot run --label ios-snapshots -- ./scripts/ios_snapshots.py
# App Store sizes (iPhone 6.9" and 6.5", iPad 13"), Midnight, five scenes, to
# ios/.store-screenshots/<set>/NN-scene.png. Same headless guard; never uploads.
ios-store-screenshots:
	commandem slot run --label iosshots -- ./scripts/ios_snapshots.py --store

ios-store-screenshots-test:
	@python3 -m unittest scripts.test_ios_snapshots

# Perceptual-hash report for `make snapshots` (Mission m-e0a9666c): report only.
snapshot-hashes-test:
	@python3 -m unittest scripts.test_snapshot_hashes

# A visible Duo device profile does not prove its iOS 27.1+ runtime exists.
# This lane fails closed in that state. Pose changes happen in Simulator;
# captures retain the exact runtime/device/display evidence, and verify requires
# Mission 595's complete matrix.
DUO_POSE ?=
ios-duo-status:
	./scripts/ios_duo.py status
ios-duo-prepare:
	./scripts/ios_duo.py prepare
ios-duo-test:
	./scripts/ios_duo.py test
ios-duo-capture:
	@test -n '$(DUO_POSE)' || (echo "usage: make ios-duo-capture DUO_POSE=book"; exit 2)
	./scripts/ios_duo.py capture '$(DUO_POSE)'
ios-duo-verify:
	./scripts/ios_duo.py verify
# Physical-device lane. Xcode/CoreDevice selects Wi-Fi when its paired tunnel
# is available and falls back to USB automatically. IOS_DEVICE is needed only
# when more than one paired physical iOS device is connected.
ios-device-status:
	IOS_DEVICE='$(IOS_DEVICE)' ./scripts/ios_device.py status
ios-device-build:
	IOS_DEVICE='$(IOS_DEVICE)' ./scripts/ios_device.py build
ios-device-test:
	IOS_DEVICE='$(IOS_DEVICE)' ./scripts/ios_device.py test
ios-device-install:
	IOS_DEVICE='$(IOS_DEVICE)' ./scripts/ios_device.py install
ios-device-launch:
	IOS_DEVICE='$(IOS_DEVICE)' ./scripts/ios_device.py launch
ios-device-approval-check:
	IOS_DEVICE='$(IOS_DEVICE)' IOS_DEVELOPMENT_TEAM='$(IOS_DEVELOPMENT_TEAM)' ./scripts/ios_device.py approval-check
ios-device-screenshot:
	IOS_DEVICE='$(IOS_DEVICE)' ./scripts/ios_device.py screenshot '$(IOS_SCREENSHOT)'
# Visual harness: render every menubar view off-screen to PNGs so a UI change
# can be eyeballed (and diffed against a prior run) before shipping. macOS +
# a debug build only; renders to $(SNAPDIR) (default ./menubar/.snapshots).
# See "How the app is tested visually" in CLAUDE.md.
SNAPDIR ?= menubar/.snapshots
# `make cli-docs` -- regenerate the COMPLETE CLI reference from the live cobra
# tree. The hand-maintained reference in README.md had drifted to 45 of ~132
# verbs with nothing guarding it; this one cannot drift because nobody writes
# it. Run it when the verb surface changes.
cli-docs:
	go run ./cmd/commandem man --markdown docs/cli-reference.md

# PATHS WITH SPACES (2026-10-20, observed with a dir under "~/Library/
# Application Support/..."): every $(SNAPDIR)/$(LIVEDIR)/$(SOAKDIR)
# reference below the Makefile is now quoted so an unquoted shell word
# doesn't fracture on an embedded space. That alone was NOT enough for the
# three env assignments that used to read $(abspath $(SNAPDIR)) /
# $(abspath $(SOAKDIR)): GNU Make's `abspath` (like `wildcard`/`realpath`)
# treats its argument as a SPACE-SEPARATED LIST OF NAMES and resolves each
# word independently, so `$(abspath /tmp/a b/c)` silently returns
# "/tmp/a /real/cwd/b/c" -- two different paths joined by a space -- no
# matter how the RESULT is quoted downstream, since the corruption happens
# in Make's own macro expansion before the shell ever sees it (verified:
# `make -f t.mk X="/tmp/a b/c"` with `$(abspath $(X))` printed exactly
# that). Those three sites now resolve the absolute path in the shell
# instead (`"$$(cd "$(DIR)" && pwd)"`), which handles an embedded space
# correctly because the whole name stays one shell word throughout.
#
# HANG budgets, NOT render budgets -- the distinction is the bug these replace.
# The old values (60s / 45s) were sized to how long a render happened to take
# when they were written. The set grew, a full render reached 64s at 78 views,
# and the 60s kill started severing the tail SILENTLY: the target reported its
# partial count as though it were complete, which is how 41-change-card sat
# unrendered while `make snapshots` printed a cheerful success line. It was also
# a RACE, so the number of views lost varied with machine load.
#
# So these are now sized for "the process is wedged", not "the render is slow",
# and a kill is a hard FAILURE with a named cause rather than a quiet shrug.
# Raise them when the set genuinely grows; the target will tell you to.
# LIVEHANG went 180 -> 600 on 2026-11-27: pristine main was killed at 180s
# after 48 states, while a LIVEHANG=900 run finished with 113 states, so the
# set outgrew the bound (not a hang). 600s still names a wedged process.
# Both went to 900 on 2026-11-28 (Mission m-03f8638e): a full
# `make live-snapshots` took 650-740s and was killed at 600s, and
# `make snapshots` was killed at its 300s default after 533 of 1216 views at
# load 7-14 (full runs take about 700s). 900s leaves about 20% margin over the
# slowest observed full run, and a wedged process is still killed (the kill
# loop below is unchanged), so a hang still fails loudly as TRUNCATED. If the
# set grows again, raise these or split the sequence rather than tuning to load.
SNAPHANG ?= 900
LIVEHANG ?= 900
ifeq ($(COMMANDEM_SNAPSHOT_PREBUILT),1)
ifneq ($(COMMANDEM_IN_VM),1)
$(error A prebuilt snapshot run requires the Tart guest)
endif
endif

snapshots:
ifneq ($(COMMANDEM_SNAPSHOT_PREBUILT),1)
	cd menubar && GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.bareRepository GIT_CONFIG_VALUE_0=all ./swiftpm.sh build -c debug --jobs 2 --build-system native
endif
	mkdir -p "$(SNAPDIR)"
	rm -f "$(SNAPDIR)"/*.png
	@guard="$$(mktemp -d /tmp/commandem-prefs-guard.XXXXXX)"; ./scripts/prefs_guard.py begin "$$guard" || exit 1; \
	snapdir_abs="$$(cd "$(SNAPDIR)" && pwd)"; \
	COMMANDEM_SNAPSHOT="$$snapdir_abs" menubar/.build/debug/CommandemMenuBar >/dev/null 2>&1 & \
	pid=$$!; killed=0; activation=0; child=0; \
	if [ "$(COMMANDEM_SNAPSHOT_PREBUILT)" = 1 ]; then \
	  for i in $$(seq 1 $$((5 * $(SNAPHANG)))); do \
	    kill -0 $$pid 2>/dev/null || break; \
	    front=$$(lsappinfo front); \
	    if [ -n "$$front" ] && lsappinfo info -only pid "$$front" | grep -Eq "(^|[^0-9])$$pid([^0-9]|$$)"; then \
	      kill $$pid 2>/dev/null; activation=1; break; \
	    fi; \
	    sleep 0.2; \
	  done; \
	else \
	  for i in $$(seq 1 $(SNAPHANG)); do kill -0 $$pid 2>/dev/null || break; sleep 1; done; \
	fi; \
	if kill -0 $$pid 2>/dev/null; then kill $$pid 2>/dev/null; killed=1; fi; \
	wait $$pid || child=$$?; \
	./scripts/prefs_guard.py verify "$$guard" || exit 1; \
	if [ $$activation = 1 ]; then echo "commandem: snapshot app activated in the guest"; exit 1; fi; \
	if [ "$(COMMANDEM_SNAPSHOT_PREBUILT)" = 1 ] && [ $$killed = 0 ] && [ $$child != 0 ]; then exit $$child; fi; \
	n=$$(ls -1 "$(SNAPDIR)"/*.png 2>/dev/null | wc -l | tr -d ' '); \
	if [ $$killed = 1 ]; then \
	  echo "commandem: TRUNCATED -- killed after $(SNAPHANG)s with $$n view(s) in $(SNAPDIR)."; \
	  echo "  The render did not finish, so the set is INCOMPLETE and the missing"; \
	  echo "  views are whichever render last. Raise SNAPHANG, or fix a genuine hang."; \
	  exit 1; \
	fi; \
	echo "commandem: rendered $$n view(s) to $(SNAPDIR)"
	@./scripts/snapshot_hashes.py "$(SNAPDIR)" || true
# `make live-snapshots` -- the OTHER visual harness: it launches the REAL
# assembled app (window on screen, real registry) and captures the composite
# window across driven states (sidebar+detail split, Settings tab filtering,
# overlays) that the off-screen `snapshots` harness structurally cannot render
# (NavigationSplitView assertion-fails off-screen). This is the surface where
# every unverified UI bug has lived. It briefly opens a window then self-quits.
# See LiveSnapshot.swift + "tested visually" in CLAUDE.md.
#
# The debug binary is codesigned here (mirroring build.sh's rationale in
# signing-identity.sh): `swift build` alone leaves it ad-hoc, and TCC's
# Screen Recording grant (needed for the compositor-level composited
# capture LiveSnapshot.swift now tries FIRST on every capture, with no
# opt-in -- see its header comment, corrected 2026-10-21) is keyed to the
# code identity -- an ad-hoc identifier embeds a changing content hash, so
# a grant made against one debug build stops matching the very next
# rebuild. scripts/sign-debug.sh signs with the same persistent "Commandem Local Development"
# (or Apple Development) identity build.sh uses gives the debug binary a
# STABLE designated requirement, so granting Screen Recording to it once
# keeps working across rebuilds. Falls back to ad-hoc (today's behavior)
# when no persistent identity exists yet; the cacheDisplay fallback in
# LiveSnapshot.swift needs no permission regardless, but may leave some
# states below the completeness floor until the grant exists.
LIVEDIR ?= menubar/.live-snapshots
# Throwaway support dir seeded with fixture projects (same seeding as the
# soak). Without it the harness's private support dir has an empty registry,
# the stream returns "projects": [] and every project-dependent state
# (sidebar, chat tabs, hover cards, agent menus) is skipped.
LIVESUPPORT ?= $(CURDIR)/menubar/.live-support
live-snapshots:
	./scripts/activation_observer.sh build
	cd menubar && GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.bareRepository GIT_CONFIG_VALUE_0=all ./swiftpm.sh build -c debug $(if $(COMMANDEM_SWIFT_JOBS),--jobs $(COMMANDEM_SWIFT_JOBS))
	./scripts/sign-debug.sh menubar/.build/debug/CommandemMenuBar
	mkdir -p "$(LIVEDIR)"
	rm -f "$(LIVEDIR)"/*.png
	rm -rf "$(LIVESUPPORT)" && mkdir -p "$(LIVESUPPORT)"
	./scripts/soak-seed-registry.sh "$(LIVESUPPORT)"
	@guard="$$(mktemp -d /tmp/commandem-prefs-guard.XXXXXX)"; ./scripts/prefs_guard.py begin "$$guard" || exit 1; \
	livedir_abs="$$(cd "$(LIVEDIR)" && pwd)"; \
	logfile="$$livedir_abs/live-snapshots.log"; \
	: > "$$logfile"; \
	obs="$$livedir_abs/activation-observer.log"; \
	./scripts/activation_observer.sh start $$$$ "$$(pwd)/menubar/.build" "$$obs" || exit 1; \
	COMMANDEM_SUPPORT_DIR="$(LIVESUPPORT)" COMMANDEM_LIVE_SNAPSHOT="$$livedir_abs" menubar/.build/debug/CommandemMenuBar >"$$logfile" 2>&1 & \
	pid=$$!; killed=0; \
	for i in $$(seq 1 $(LIVEHANG)); do kill -0 $$pid 2>/dev/null || break; sleep 1; done; \
	if kill -0 $$pid 2>/dev/null; then kill $$pid 2>/dev/null; killed=1; fi; \
	status=0; \
	if [ $$killed = 0 ]; then wait $$pid; status=$$?; fi; \
	./scripts/activation_observer.sh stop "$$obs"; guardstatus=$$?; \
	if [ $$guardstatus -ne 0 ]; then \
	  echo "commandem: live-snapshots FAILED -- activation observer verdict is not GREEN (exit $$guardstatus: 3 = the app activated and was killed, 2 = INCONCLUSIVE)."; \
	  echo "  The live harness must never take the owner's desktop (no-activate mode,"; \
	  echo "  directive 2026-11-28). See $$obs and $$logfile."; \
	  ./scripts/prefs_guard.py verify "$$guard"; exit 1; \
	fi; \
	./scripts/prefs_guard.py verify "$$guard" || exit 1; \
	n=$$(ls -1 "$(LIVEDIR)"/*.png 2>/dev/null | wc -l | tr -d ' '); \
	echo "commandem: --- CAPTURE SUMMARY ($$logfile) ---"; \
	grep "CAPTURE SUMMARY\|INCOMPLETE\|FAILING:\|SKIP vm-only\|VM-ONLY SKIPPED\|PRECONDITION SKIPPED" "$$logfile" || echo "commandem: no CAPTURE SUMMARY line found in $$logfile (did the app exit before reaching it?)"; \
	if [ $$killed = 1 ]; then \
	  echo "commandem: TRUNCATED -- killed after $(LIVEHANG)s with $$n state(s) in $(LIVEDIR). See $$logfile."; \
	  exit 1; \
	fi; \
	echo "commandem: captured $$n live window state(s) to $(LIVEDIR)"; \
	if [ $$status -ne 0 ]; then \
	  echo "commandem: live-snapshots FAILED (exit $$status) -- at least one assembled-window"; \
	  echo "  capture this doctrine relies on came out incomplete (below the opaque-content"; \
	  echo "  floor). See the INCOMPLETE line(s) above and $$logfile for detail. Grant this"; \
	  echo "  debug build Screen Recording (see signing-identity.sh), or re-run with"; \
	  echo "  COMMANDEM_LIVE_SNAPSHOT_ALLOW_INCOMPLETE=1 to accept the gap."; \
	  exit $$status; \
	fi
# `make live-snapshots-vm` -- the same harness inside the Tart VM with activation
# ON (vm-only checks run for real), headless, so the owner's desktop is never
# touched (directive 2026-11-28). Builds the debug app, then scripts/vm-run.sh.
# `make live-snapshots-vm PLANT=blank:live-07-chat-document` is the red control.
live-snapshots-vm:
	./scripts/live-snapshots-vm.sh
# `make swift-test-batch-vm` -- the full Swift batch (ordinary, relaunch, snapshot cohorts)
# inside the Tart VM, headless. Builds the test products and debug app on the host (no
# activation), then scripts/swift-test-batch-vm.sh. Prints `swift-test-batch-vm: full=N
# relaunch=N snapshot=N` and exits non-zero unless all are 0.
# Planted control: `make swift-test-batch-vm PLANT_TEST_FAILURE=1` must exit non-zero.
# BATCH_COHORTS="relaunch" runs a subset. See docs/testing.md.
swift-test-batch-vm:
	./scripts/swift-test-batch-vm.sh
# `make soak-vm` -- the interaction soak in the Tart VM (the host `make soak` launches the
# app and is refused on the host). SOAK_PLANT=nopass is the red control.
soak-vm:
	./scripts/soak-vm.sh
# `make packaged-install-check-vm VM=commandem-sonoma-qa [APP=Commandem.app|.zip]` -- the
# packaged-app install check (RC runbook F2). PLANT=corrupt-bundle is the red control.
packaged-install-check-vm:
	COMMANDEM_TEST_VM=$(or $(VM),commandem-sonoma-qa) ./scripts/packaged-install-check-vm.sh $(APP)
# `make your-day` -- the owner's everyday flows against the REAL assembled app
# with fake agents (test/fakeagents), isolated HOME/support/prefs, Midnight
# theme. Report: menubar/.build/your-day/report-<timestamp>.json. See
# scripts/your-day.sh and docs/testing.md. `make your-day-control CONTROL=name`
# breaks what a flow guards and requires the flow to FAIL.
your-day:
	./scripts/your-day.sh $(if $(FILTER),--filter $(FILTER))
your-day-control:
	./scripts/your-day.sh --control $(CONTROL)
# `make soak` -- the INTERACTION soak, the third harness and the REQUIRED bar
# for UI-perf changes. Doctrine: idle-clean is not evidence for typing-driven
# classes; a UI-perf change ships only after soak passes. It launches the real
# app beside any running one (singleton bypassed), points it at a THROWAWAY
# support dir (so the live app's render_storms.log can't fail or mask the
# verdict, and soak writes touch no real state), then TYPES into the composer
# via real AppKit key events at human cadence for $(SOAKSECS)s while
# background chats churn and the selection rotates across 3 projects. Spawns
# NO claude sessions (zero cloud spend). FAILS on any STALL/HANG/STORM line
# or new hang sample, printing the offenders. See LiveSoak.swift + "How the
# app is tested under interaction" in CLAUDE.md.
SOAKSECS ?= 90
SOAKDIR ?= /tmp/commandem-soak-support
# Synthetic resume-menu sessions (field: this repo has 82; the menu caps at 15).
# An EMPTY menu was why the soak missed the composer pop-up class.
SOAKSESSIONS ?= 40
# Second-pane composition: diff (the original gate) or roadmap (the field
# composition of the 2026-08-11/12 wedges: streaming chat + 140-phase companion).
SOAKSECOND ?= diff
# soak-preflight: refuse to produce numbers nobody can trust.
#
# Written 2026-08-19 after a whole session of soak rates was thrown away. The
# machine had an unrelated process at ~141% CPU (plus WindowServer ~47%) the
# entire time, so ambient load sat at 6-7 on 16 cores with NOTHING running --
# and this harness measures main-thread wedges, which is exactly what ambient
# load induces. The tell was a contradiction, not care: a batch reported 8/8
# FAIL while a hand-run rep of the identical command passed minutes later.
#
# Two guards, because two things went wrong:
#   1. LOAD. A busy machine makes the gate fail for reasons that have nothing
#      to do with the code under test. 0.35 load/core is well under the 0.6
#      saturation calibration, so this refuses only when the machine is
#      genuinely contended -- and it NAMES the top consumers, since "close
#      whatever that is" is the actual fix.
#   2. CONCURRENCY. $(SOAKDIR) is a single fixed path that the target wipes on
#      entry, so two soaks silently trample each other's storm log -- and the
#      trampled log is what PASS/FAIL is read from.
# COMMANDEM_SOAK_ALLOW_BUSY=1 overrides the load guard, loudly. The
# concurrency guard has no override: two runs sharing one support dir is not a
# trade-off, it is a broken measurement.
# `make soak` launches the real app on the host, so it refuses (owner directive 2026-11-28).
# The VM target is `make soak-vm`; COMMANDEM_IN_VM=1 (set by the guest) is the only way past.
soak-refuse-host:
	@if [ "$$COMMANDEM_IN_VM" != 1 ]; then \
		echo "commandem: soak REFUSED on the host: it launches the app and types into it. Use: make soak-vm (Tart VM, headless)." >&2; \
		exit 1; \
	fi
soak-preflight:
	@# Match the EXECUTABLE, not any command line mentioning the module. A bare
	@# -f "CommandemMenuBar" also matches swift-frontend's `-module-name
	@# CommandemMenuBar`, so the guard refused every soak while a build (or the
	@# post-commit hook) was running -- a false refusal on the gate that is
	@# supposed to make soaking trustworthy.
	@if pgrep -f "/(debug|release)/CommandemMenuBar$$|CommandemMenuBar\.app/Contents/MacOS/" >/dev/null 2>&1; then \
		echo "commandem: soak REFUSED -- another CommandemMenuBar is running."; \
		echo "  Two soaks share $(SOAKDIR) and overwrite each other's render_storms.log,"; \
		echo "  which is the file PASS/FAIL is read from. Wait for it, or pkill it."; \
		exit 1; \
	fi
	@# Absolute /usr/sbin/sysctl, and FAIL CLOSED when load can't be read: a
	@# background shell without /usr/sbin on PATH once made sysctl "command not
	@# found", busy became empty, `[ "" -ge 35 ]` errored false, and three soaks
	@# ran unrefused at 110-140% load (2026-10-29) -- a gate that silently opens
	@# on its own measurement failure is worse than no gate.
	@cores=$$(/usr/sbin/sysctl -n hw.ncpu 2>/dev/null); \
	load=$$(/usr/sbin/sysctl -n vm.loadavg 2>/dev/null | awk '{print $$2}'); \
	busy=$$(echo "$$load $$cores" | awk '$$2 > 0 {printf "%d", ($$1 / $$2) * 100}'); \
	case "$$busy" in ''|*[!0-9]*) \
		if [ -z "$$COMMANDEM_SOAK_ALLOW_BUSY" ]; then \
			echo "commandem: soak REFUSED -- could not measure machine load (cores='$$cores' load='$$load')."; \
			echo "  The busy gate fails closed: an unmeasured machine is not a quiet one."; \
			exit 1; \
		fi; busy=0;; \
	esac; \
	if [ "$$busy" -ge 35 ] && [ -z "$$COMMANDEM_SOAK_ALLOW_BUSY" ]; then \
		echo "commandem: soak REFUSED -- machine is busy ($$load load / $$cores cores = $$busy%)."; \
		echo "  This harness measures MAIN-THREAD wedges, which ambient load induces on its"; \
		echo "  own, so a rate measured here is not evidence about the code. Top consumers:"; \
		ps aux | sort -rk3 | head -4 | awk '{printf "    %6s%%  %s\n", $$3, $$11}'; \
		echo "  Quiet the machine and re-run, or set COMMANDEM_SOAK_ALLOW_BUSY=1 to proceed"; \
		echo "  knowing the result is not trustworthy."; \
		exit 1; \
	fi

# COMMANDEM_SOAK_HOME_WIDGETS supplies a home_widgets preference string.
# LiveSoak writes it to the throwaway support settings.toml before model launch.
soak: soak-refuse-host soak-preflight
	cd menubar && GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.bareRepository GIT_CONFIG_VALUE_0=all ./swiftpm.sh build -c debug
	rm -rf "$(SOAKDIR)" && mkdir -p "$(SOAKDIR)"
	./scripts/soak-seed-registry.sh "$(SOAKDIR)"
	@guard="$$(mktemp -d /tmp/commandem-prefs-guard.XXXXXX)"; ./scripts/prefs_guard.py begin "$$guard" || exit 1; \
	COMMANDEM_SOAK=1 COMMANDEM_SOAK_SECONDS=$(SOAKSECS) \
	COMMANDEM_SOAK_SESSIONS=$(SOAKSESSIONS) COMMANDEM_SOAK_SECOND=$(SOAKSECOND) \
	COMMANDEM_SUPPORT_DIR="$(SOAKDIR)" COMMANDEM_RENDER_NO_NOTIFY=1 \
	menubar/.build/debug/CommandemMenuBar >"$(SOAKDIR)/soak.log" 2>&1; st=$$?; \
	./scripts/prefs_guard.py verify "$$guard" || exit 1; \
	grep -E "commandem-soak:" "$(SOAKDIR)/soak.log" || true; \
	if [ $$st -eq 0 ] && grep -q "commandem-soak: PASS" "$(SOAKDIR)/soak.log"; then \
		echo "commandem: soak PASS"; exit 0; \
	else \
		if grep -qE "STALL detected|HANG main" "$(SOAKDIR)/render_storms.log" 2>/dev/null; then \
			echo "commandem: soak FAIL -- reproduced main-thread trouble:"; \
			grep -hE "STALL detected|HANG main|HANG auto-restart" "$(SOAKDIR)/render_storms.log" | tail -3; \
		else \
			echo "commandem: soak FAIL (exit $$st; a pass REQUIRES the explicit PASS line -- an early exit 0 is not evidence)"; \
		fi; exit 1; \
	fi
# soak-ax: the soak under an ATTACHED ACCESSIBILITY CLIENT -- the composition
# the OWNER actually runs (VS Code / Claude Code hold AX connections to every
# app), and the first harness configuration that reproduces the field freeze
# signature on demand (2026-08-14: 3/3 AX arms wedged with the field's exact
# instrument signature vs 0/3 without).
#
# Two structural differences from `soak`, both load-bearing:
#   1. It launches the BUNDLED app through LaunchServices (`open --env`).
#      The plain `soak` target runs the raw .build executable, which the AX
#      subsystem never registers -- it exposes ONE element, i.e. no
#      accessibility tree at all. That is why five weeks of fixtures could
#      not reproduce a class that depends on AX tree building.
#   2. It attaches scripts/axwalk.swift, which reads the hierarchy on a loop
#      the way a real assistive client does. AX reads are serviced on the
#      TARGET'S MAIN THREAD, so this competes with layout exactly as the
#      field does.
#
# Requires Accessibility permission for the runner (axwalk refuses loudly
# without it, rather than silently measuring nothing).
soak-ax:
	cd menubar && ./build.sh debug >/dev/null 2>&1 || (echo "commandem: bundled debug build failed"; exit 1)
	swiftc -O scripts/axwalk.swift -o "$(SOAKDIR)-axwalk" 2>/dev/null || swiftc scripts/axwalk.swift -o "$(SOAKDIR)-axwalk"
	rm -rf "$(SOAKDIR)" && mkdir -p "$(SOAKDIR)"
	@LIVE="$$(pgrep -f 'Commandem.app/Contents/MacOS/Commandem' | tr '\n' ' ')"; \
	soakdir_abs="$$(cd "$(SOAKDIR)" && pwd)"; \
	open -n -a "$(PWD)/menubar/.build/Commandem.app" \
		--env COMMANDEM_SOAK=1 --env COMMANDEM_SOAK_SECONDS=$(SOAKSECS) \
		--env COMMANDEM_SOAK_SESSIONS=$(SOAKSESSIONS) --env COMMANDEM_SOAK_SECOND=$(SOAKSECOND) \
		--env COMMANDEM_SUPPORT_DIR="$$soakdir_abs" --env COMMANDEM_RENDER_NO_NOTIFY=1; \
	sleep 20; \
	PID=""; for p in $$(pgrep -f 'Commandem.app/Contents/MacOS/Commandem'); do \
		case " $$LIVE " in *" $$p "*) ;; *) PID=$$p ;; esac; done; \
	if [ -z "$$PID" ]; then echo "commandem: soak-ax FAIL (harness app never launched)"; exit 1; fi; \
	echo "commandem: soak-ax walking pid $$PID"; \
	"$(SOAKDIR)-axwalk" $$PID $(SOAKSECS) > "$(SOAKDIR)/axwalk.log" 2>&1 & \
	AXPID=$$!; \
	while ps -p $$PID >/dev/null 2>&1; do sleep 3; done; \
	kill $$AXPID 2>/dev/null; \
	tail -1 "$(SOAKDIR)/axwalk.log"; \
	if grep -qE "STALL|HANG|STORM" "$(SOAKDIR)/render_storms.log" 2>/dev/null; then \
		echo "commandem: soak-ax FAIL -- reproduced main-thread trouble under an AX client:"; \
		grep -hE "STALL detected|HANG main" "$(SOAKDIR)/render_storms.log" | tail -3; exit 1; \
	else \
		echo "commandem: soak-ax PASS (no STALL/HANG/STORM under an attached AX client)"; \
	fi

# Mission 805 (mobile-first web client, docs/design-web-client.md). Builds
# web/dist/app.js + app.css via the esbuild Go API (web/gen) -- NOT the npm
# esbuild CLI, so this step itself needs no Node, only the already-committed
# `web/package-lock.json`'s packages on disk once (`cd web && npm install`,
# a one-time dev step; go install/make install never run this). Run after
# changing anything under web/src and commit the regenerated web/dist/ --
# TestWebClientDistInSync (package web) fails CI/review if it drifts.
web-client-build:
	go generate ./web/...
	@echo "commandem: rebuilt web/dist/ -- review the diff and commit it"

# TypeScript's structural checker (esbuild only strips types, never checks
# them). Dev-only Node gate, deliberately NOT part of the pre-commit/pre-push
# hook chain or `ci-local` (docs/design-web-client.md section 1.4) -- Node
# stays an optional, disclosed toolchain dependency (see `commandem doctor
# --deps`), never a requirement to build or test the Go core.
web-client-typecheck:
	cd web && npm run typecheck

# The TS-side unit tests (Poller guard/backoff, label formatting -- docs/
# design-web-client.md section 6.4): node:test, zero test-framework
# dependency. `go run ./web/gen -tests-out` transpiles each *.test.ts via
# esbuild's Go API first (pretest in web/package.json), so this also needs
# `cd web && npm install` once for react/react-dom/@types/* to resolve.
web-client-test:
	cd web && npm test

# Push relay Worker tests (workers/push-relay): node:test against the Worker
# module with a fake fetch, in-memory KV and throwaway keys. No npm install,
# no network, no Cloudflare resources. Needs only Node; without it the target
# says so loudly and skips, like the web client targets.
push-relay-test:
	@if command -v node >/dev/null 2>&1; then \
		cd workers/push-relay && node --test test/relay.test.mjs; \
	else \
		echo "commandem: push-relay-test SKIPPED: node not installed (the Worker tests did not run)"; \
	fi

vet:
	go vet ./...
fmt:
	gofmt -w ./cmd ./internal
# lint must not depend on fmt: running `gofmt -w` first made the -l check below
# unable to ever fail. Run `make fmt` to fix what lint reports.
lint: vet
	@UNFORMATTED=$$(gofmt -l ./cmd ./internal); \
	if [ -n "$$UNFORMATTED" ]; then \
		echo "commandem: unformatted files:"; echo "$$UNFORMATTED"; exit 1; \
	fi
coverage:
	scripts/git-hooks/go-test-capped.sh -coverprofile=/tmp/commandem-coverage.out ./...
	go tool cover -html=/tmp/commandem-coverage.out -o /tmp/commandem-coverage.html
	@echo "commandem: coverage report at /tmp/commandem-coverage.html"

# Scan the actual call paths for known vulnerabilities (stdlib + deps).
# The toolchain pin in go.mod keeps the stdlib patched; re-run this after
# a Go release to find the next patch to bump to. Installs govulncheck on
# demand if absent.
vulncheck:
	@GOVC="$$(go env GOPATH)/bin/govulncheck"; \
	[ -x "$$GOVC" ] || GOTOOLCHAIN=$$(go env GOVERSION) go install golang.org/x/vuln/cmd/govulncheck@latest; \
	"$$GOVC" ./...

# golangci-lint with the SAME pinned version + config CI uses
# (.github/workflows/ci.yml / .golangci.yml). Installed from source with the
# REPO'S toolchain forced: a bare `go install` inherits the TOOL's own go.mod
# toolchain (1.25) and the binary then refuses to analyze this tree's go 1.26
# (verified failing locally); the prebuilt-binary install script failed a
# tarball checksum when tried. GOTOOLCHAIN=$(go env GOVERSION) resolves to the
# toolchain go.mod pins, so the lint binary always matches the tree it lints.
golangci:
	@GCL="$$(go env GOPATH)/bin/golangci-lint"; \
	{ [ -x "$$GCL" ] && "$$GCL" version 2>/dev/null | grep -qF "2.14.0 built with $$(go env GOVERSION) "; } || \
	  GOTOOLCHAIN=$$(go env GOVERSION) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.14.0; \
	"$$GCL" run ./...

# The whole server-side CI gate, run LOCALLY (quota decision 2026-09-12:
# the account hit 90% of its monthly Actions minutes, so per-push CI is off
# fleet-wide and this target is the equivalent enforcement). Matches
# .github/workflows/ci.yml: build + gofmt/vet + tests + govulncheck +
# golangci-lint. The pre-commit/pre-push hooks already run the first three;
# run this before a release tag or on demand for the full parity check.
ci-local: build lint test docs-freshness push-relay-test release-script-test cross-check vulncheck golangci
	@echo "commandem: local CI gate passed (build + fmt/vet + test + docs-freshness + push-relay-test + release-script-test + cross-check + govulncheck + golangci-lint)"

# Local model stress battery, tier-2 controls (internal/harnesstest): builds the
# 14 deliberately broken commandem binaries with `go build -overlay` and
# requires each named check to turn red. Gated behind COMMANDEM_HARNESS_MUTANTS
# because 14 builds are too heavy for the default `go test`.
harness-mutants:
	COMMANDEM_HARNESS_MUTANTS=1 commandem slot run --label harness-mutants -- scripts/git-hooks/go-test-capped.sh ./internal/harnesstest/ -run TestMutants -v -count=1 -timeout 60m

# Cross-compile the whole module on Windows and Linux. Windows vet also
# checks test sources for platform-specific syscalls and build-tag gaps.
# Native execution is covered separately; ci-local invokes this gate.
cross-check:
	@echo "commandem: cross-checking Windows and Linux builds and Windows vet..."
	GOOS=windows GOARCH=amd64 go build ./...
	GOOS=windows GOARCH=amd64 go vet ./...
	GOOS=windows GOARCH=arm64 go build ./...
	GOOS=windows GOARCH=arm64 go vet ./...
	GOOS=linux GOARCH=amd64 go build ./...
	GOOS=linux GOARCH=arm64 go build ./...
	@echo "commandem: cross-check OK (four builds, Windows vet on both architectures)"

# Install the tracked git hooks into this clone's .git/hooks: the
# post-commit auto-installer (a committed Go/Swift change rebuilds +
# installs the artifact the app runs, so a `git commit` is never silently
# stale) and the pre-push roadmap-commit binding (feat/fix/perf pushes
# must update the managed [[mission]] block or carry a Mission: N trailer).
# Re-run after a fresh clone. (pre-commit stays framework-managed; an
# existing pre-push we did not write is left alone -- same courtesy.)
hooks: build
	@set -e; \
	./commandem merge-driver install "$(CURDIR)"; \
	HOOKDIR="$$(git rev-parse --git-path hooks)"; \
	install -m 0755 scripts/git-hooks/post-commit "$$HOOKDIR/post-commit"; \
	echo "commandem: installed post-commit hook -> $$HOOKDIR/post-commit"; \
	install -m 0755 scripts/git-hooks/post-merge "$$HOOKDIR/post-merge"; \
	echo "commandem: installed post-merge hook -> $$HOOKDIR/post-merge"; \
	bash scripts/git-hooks/install-merge-guard.sh; \
	install -m 0755 scripts/git-hooks/commit-msg "$$HOOKDIR/commit-msg"; \
	echo "commandem: installed commit-msg hook -> $$HOOKDIR/commit-msg"; \
	install -m 0755 scripts/git-hooks/prepare-commit-msg "$$HOOKDIR/prepare-commit-msg"; \
	echo "commandem: installed prepare-commit-msg hook -> $$HOOKDIR/prepare-commit-msg"; \
	if [ -f "$$HOOKDIR/pre-push" ] && ! grep -q "commandem pre-push" "$$HOOKDIR/pre-push"; then \
		echo "commandem: existing unrelated pre-push hook found -- NOT overwriting."; \
		echo "commandem: chain scripts/git-hooks/pre-push from $$HOOKDIR/pre-push yourself."; \
	else \
		install -m 0755 scripts/git-hooks/pre-push "$$HOOKDIR/pre-push"; \
		echo "commandem: installed pre-push hook -> $$HOOKDIR/pre-push"; \
	fi

# Release notes from git history. The repo commits under Conventional
# Commits, so the history IS structured changelog data -- generating beats
# re-typing it by hand, which is how everything since v1.1.0 ended up under
# one [Unreleased] heading. Prints to stdout for review; never rewrites
# CHANGELOG.md, because a generated draft still needs a human to say what
# actually changed for a user.
.PHONY: changelog changelog-all
changelog:
	@./scripts/gen-changelog.sh

changelog-all:
	@./scripts/gen-changelog.sh --all

# Android client (android/). Toolchain env is set FOR THIS TARGET ONLY
# (shell-local to each recipe line's command), never exported globally --
# it must not leak into any Go/Swift target that happens to run after it in
# the same `make` invocation. JAVA_HOME/ANDROID_SDK_ROOT are overridable so
# a machine with its own install still works; the defaults match the
# command-line-tools layout documented in android/README.md.
ANDROID_JAVA_HOME ?= $(shell brew --prefix openjdk@21 2>/dev/null)/libexec/openjdk.jdk/Contents/Home
ANDROID_SDK_ROOT ?= /opt/homebrew/share/android-commandlinetools
android-test: generate-contract-kotlin
	cd android && JAVA_HOME="$(ANDROID_JAVA_HOME)" ANDROID_SDK_ROOT="$(ANDROID_SDK_ROOT)" ANDROID_HOME="$(ANDROID_SDK_ROOT)" \
		nice -n 10 ./gradlew testDebugUnitTest --no-daemon --max-workers=2 -Pkotlin.compiler.execution.strategy=in-process
	@if "$(ANDROID_SDK_ROOT)/platform-tools/adb" devices 2>/dev/null | grep -qE '\tdevice$$'; then \
		cd android && JAVA_HOME="$(ANDROID_JAVA_HOME)" ANDROID_SDK_ROOT="$(ANDROID_SDK_ROOT)" ANDROID_HOME="$(ANDROID_SDK_ROOT)" \
			nice -n 10 ./gradlew connectedDebugAndroidTest --no-daemon --max-workers=2 -Pkotlin.compiler.execution.strategy=in-process; \
	else \
		echo "android-test: no connected device/emulator -- skipping instrumented tests (see android/README.md to start one)"; \
	fi

# Repeatable Play screenshots (scripts/play_screenshots.py): builds the debug
# app, drives demo mode in headless emulators (one at a time, load under 40),
# strips alpha, checks Play's per-set rules and writes manifest.json. Output
# defaults to a dated folder under <support>/store-assets/play/. Nothing is
# uploaded. Pass PLAY_SCREENSHOT_ARGS='--sets phone --out DIR' or '--dry-run'.
play-screenshots:
	@go build -o scripts/.play-shots-commandem ./cmd/commandem && \
		COMMANDEM_BIN=$(CURDIR)/scripts/.play-shots-commandem python3 scripts/play_screenshots.py $(PLAY_SCREENSHOT_ARGS); \
		rc=$$?; rm -f scripts/.play-shots-commandem; exit $$rc

play-screenshots-test:
	@python3 -m unittest scripts.test_play_screenshots

# Signed release bundle for Play (ai.commandem). Fails with a clear
# message when the owner's upload key is not configured; see
# scripts/android-release.sh for the environment variables and the gitignored
# android/keystore.properties. Never uploads. `make android-release
# ANDROID_RELEASE_ARGS=--check` only checks the configuration.
android-release:
	@JAVA_HOME="$(ANDROID_JAVA_HOME)" ANDROID_SDK_ROOT="$(ANDROID_SDK_ROOT)" ANDROID_HOME="$(ANDROID_SDK_ROOT)" \
		scripts/android-release.sh $(ANDROID_RELEASE_ARGS)

android-release-test:
	python3 -m unittest scripts.test_android_release

# --- API contract client codegen (docs/design-api-contract.md section 5) --
#
# DEV-TIME ONLY, never a `go install` dependency: every target below runs
# `npx` against the CHECKED-IN contract/schema/*.json files, never against
# a live server, and `go install github.com/CommandemAI/commandem/cmd/commandem@latest`
# never touches npx/node (verify with `go list -deps ./cmd/commandem` --
# internal/contract/gen, the Go schema generator, is its own `package main`
# invoked by `go generate`/`contract-schema` below and is likewise never
# imported by cmd/commandem). Output lands in contract/gen/: a tracked
# TS/Kotlin subset is freshness-checked by check-contract-clients; extra
# outputs stay ignored. The schemas ARE committed. Never hand-edit either.
#
# Each npx call pins an exact version so a fresh machine reproduces the
# same generator without a global install (`--yes` auto-confirms the
# one-time download into npm's own ~/.npm/_npx cache, never this repo).
# If the network or npx is unavailable, the target fails loudly with a
# pointer back here rather than silently producing nothing -- per the
# Mission 830 task 3 instruction, this is written and documented either
# way; a CI/offline run simply doesn't get fresh output until network is
# available (the committed schema files are the source of truth either
# way, so a stale/missing contract/gen/ tree never breaks the build).
CONTRACT_SCHEMA_DIR := contract/schema
CONTRACT_GEN_DIR := contract/gen

# Regenerate the checked-in JSON Schema files from the Go types
# (internal/contract.Payloads()). This is the Go-only half (no npx); the
# two targets below consume its OUTPUT, so run this first when a
# contract.go type changed.
generate-contract-schema:
	go generate ./internal/contract/...

# TypeScript interfaces consumed by web/src/api/types.ts. Regenerate these
# before web's TypeScript check after a contract change.
generate-contract-ts:
	@mkdir -p $(CONTRACT_GEN_DIR)/typescript
	@for f in $(CONTRACT_SCHEMA_DIR)/*.v1.json; do \
		name=$$(basename "$$f" .v1.json); \
		echo "commandem: generating TypeScript for $$name"; \
		npx --yes json-schema-to-typescript@15.0.3 "$$f" \
			--cwd $(CONTRACT_SCHEMA_DIR) \
			-o $(CONTRACT_GEN_DIR)/typescript/$$name.ts \
			--bannerComment "// AUTO-GENERATED from contract/schema/$$name.v1.json by \`make generate-contract-ts\`. Do not hand-edit." \
			|| { echo "commandem: json-schema-to-typescript failed for $$name (npx/network unavailable? see docs/design-api-contract.md section 5)" >&2; exit 1; }; \
	done
	@echo "commandem: wrote $(CONTRACT_GEN_DIR)/typescript/*.ts"

# Kotlin (kotlinx.serialization) data classes consumed directly by Android's
# additional source set. Per-payload packages avoid collisions between
# quicktype's independently named nested classes (e.g. session/list items).
# Optional client properties preserve tolerant reads from older servers;
# this does not relax the canonical schema or server validation. Adapters
# supply presentation defaults; missing capability fields deny mutation.
# The script stages output and replaces files only after every schema
# generated; see scripts/generate-contract-kotlin.sh.
generate-contract-kotlin:
	@scripts/generate-contract-kotlin.sh $(CONTRACT_SCHEMA_DIR) $(CONTRACT_GEN_DIR)/kotlin
	@echo "commandem: Android source set consumes app.commandem.android.contract.<payload>"

# C# records for the WinUI 3 client (Mission m-eced4d8a), windows/
# Commandem.Contract/Generated/. Unlike the TS/Kotlin targets above, this
# is Go-only (no npx/dotnet-tool step) -- the same reflection walker
# GenerateSchema uses, emitting C# text instead of JSON Schema -- so its
# output is COMMITTED like contract/schema/*.v1.json, not gitignored dev-
# time output. internal/contract/csharp_test.go's TestContractCSharpInSync
# is the drift gate. See internal/contract/csharp.go's package doc comment
# for why the Go-emitter path was chosen over NSwag (docs/design-api-
# contract.md section 5's C# row, decided once Mission m-eced4d8a started).
generate-contract-cs:
	@mkdir -p windows/Commandem.Contract/Generated
	go run ./internal/contract/gen -lang csharp -out windows/Commandem.Contract/Generated
	@echo "commandem: wrote windows/Commandem.Contract/Generated/*.g.cs"

# Explicit selected Swift news/catalog slices only; no app migration and no
# dependency from generate-clients, go:generate or CLI installation.
generate-contract-swift-news:
	go run ./internal/contract/gen -lang swift -payloads project_news,project_news_unavailable,agent_catalog -out contract/gen/swift

# Explicit dev-only gate: cached Node generators are required; never a Go
# build/install prerequisite. Regenerate privately and compare indexed bytes.
check-contract-clients:
	@python3 scripts/check_contract_clients.py

generate-clients: generate-contract-ts generate-contract-kotlin generate-contract-cs

# Licence guard (2026-11-16): CodeEditLanguages and CodeEditSymbols have no
# licence and must not be built into or shipped in the app. `licence-guard`
# greps menubar/; `licence-guard-app APP=...` checks a built .app (bundle
# names and the main binary). Fixture tests prove each can fail.
APP ?= /Applications/Commandem.app
.PHONY: licence-guard licence-guard-app
# By-name diff of `commandem man --json` vs gallery/reference-cli.json (read-only).
.PHONY: cli-pin-diff
cli-pin-diff:
	python3 -I scripts/cli-pin-diff.py

licence-guard:
	@python3 -I scripts/test_check_no_codeedit_languages.py
	@python3 -I scripts/check_no_codeedit_languages.py source .
	@python3 -I scripts/test_check_grammar_probe_files.py
	@python3 -I scripts/check_grammar_probe_files.py
licence-guard-app:
	@python3 -I scripts/check_no_codeedit_languages.py app "$(APP)"

# Read-only gate for explicitly supplied, separately built app executables.
# Debug must contain the reserved marker and defined driver witness; Release
# must exclude the live environment namespace and defined driver families.
# No build, launch, signing, install, or XCTest dependency is implicit here.
# Actual private Debug scenario and compiled guard-leak control are separate.
TEST_DRIVER_DEBUG_BINARY ?=
TEST_DRIVER_RELEASE_BINARY ?=
.PHONY: test-driver-release-absence
test-driver-release-absence:
	@if [ -z "$(TEST_DRIVER_DEBUG_BINARY)" ] || [ -z "$(TEST_DRIVER_RELEASE_BINARY)" ]; then \
		echo "test-driver-release-absence: supply TEST_DRIVER_DEBUG_BINARY and TEST_DRIVER_RELEASE_BINARY (separately built executables)." >&2; \
		exit 2; \
	fi
	@python3 scripts/check_debug_app_test_driver_absence.py \
		--debug-binary "$(TEST_DRIVER_DEBUG_BINARY)" \
		--release-binary "$(TEST_DRIVER_RELEASE_BINARY)" --json
