# obor (Go). `make build` → dist/obor (OUT elsewhere), `make test` → go test ./..., `make check` → the merge gate (commands.check),
# `make check-affected` → its per-merge tier (commands.check_affected), `make check-compile` → the merge slot's
# compile tier (commands.compile), `make check-retest` → a red lane test's failing tests once more
# (commands.retest), `make check-web` → the page's checks (merge.by_path.rules "web"), `make web-deps` → the page's
# node_modules from one machine-level copy per lockfile, `make check-release` → the
# kit's own release tooling (the Makefile, scripts/, install.sh; tests/release),
# `make check-budget` → the nightly test budget (tests/budget),
# `make linux-image` → the local Linux guest image check-linux runs the suite in (scripts/check-linux),
# `make check-linux` → `make check` in a Linux container on this Mac (scripts/check-linux),
# `make linux-machine-image` → the local Linux machine image check-linux-machine runs a Container Machine in (scripts/check-linux),
# `make check-linux-machine` → the tests needing a user manager or a session bus in a Container Machine on this Mac (scripts/check-linux),
# `make check-linux-terminal TERMINAL=hc|rex` → the agent-free hc or rex tiers in a Container Machine on this Mac (scripts/check-linux),
# `make check-race` → the nightly's non-gating race line (commands.race),
# `make conformance-live` → the nightly's live tiers for claude, codex, opencode, agy and pi when their versions changed
# (commands.conformance_live),
# `make trim-go-cache` → every entry of the Go build cache (commands.trim_go_cache, nightly),
# `make vulncheck` → the nightly's pinned govulncheck (commands.check_milestone),
# `make deadcode` → its dead-code check, `make deps` → a warm module cache for an offline machine, `make upgrade-check`
# → the previous release upgraded to this build (tests/upgrade),
# `make release V=x.y.z` → the whole release (scripts/release); `make ship` → the owner's sign, notarize and tag of a held
# release, then push, publish and install (scripts/ship, scripts/sign); `make release` without V → only the local
# release files; `make publish` → the four of them to a GitHub release (explicit, outward-facing).
GO ?= go
# GOFLAGS carries -trimpath for every Go command of every target: without it Go puts the package's directory
# into a compile's cache key, so each of the ~9 worktrees caches its own copy of every package at every commit. A
# GOFLAGS from the environment (a lane's, from this project's slots.lane_env: -p and -trimpath) is kept, and -trimpath
# is added once.
GOFLAGS := $(strip $(filter-out -trimpath,$(GOFLAGS)) -trimpath)
export GOFLAGS
# OUT is where build writes the binary: dist/obor in the kit as always, and another path for a build that runs outside the
# kit.
OUT ?= dist/obor
VERSION_FILE := VERSION
VERSION := $(shell cat $(VERSION_FILE))
# The version stamped into the binary (-X): the tag when HEAD is exactly at one (v0.14.0 at a release), else the newest
# release tag by version order plus -dev+<short sha> (v0.14.0-dev+abc1234, -dirty when the tree is modified) — release
# tags sit on release commits off main, so `git describe` on main names an older tag. Else the VERSION file's
# bare number with a v (v0.14.0) when this is not a git checkout or has no release tag. `make release` always stamps
# v$(VERSION): its binaries are built before the release commit (with their catalog) is tagged.
BUILD_VERSION := $(shell dirty=; [ -z "$$(git status --porcelain --untracked-files=no 2>/dev/null)" ] || dirty=-dirty; \
	tag=$$(git describe --tags --exact-match 2>/dev/null) || tag=; \
	if [ -n "$$tag" ]; then printf '%s%s\n' "$$tag" "$$dirty"; exit 0; fi; \
	tag=$$(git tag --list 'v*' --sort=-v:refname 2>/dev/null | head -n 1); \
	sha=$$(git rev-parse --short HEAD 2>/dev/null) || exit 1; \
	[ -n "$$tag" ] || exit 1; \
	printf '%s-dev+%s%s\n' "$$tag" "$$sha" "$$dirty")
ifeq ($(strip $(BUILD_VERSION)),)
BUILD_VERSION := v$(shell cat $(VERSION_FILE))
endif
GOOS_LIST := darwin linux
GOARCH_LIST := arm64 amd64
# The release's binaries: obor, one per platform (GOOS_LIST × GOARCH_LIST); the kit's agent kinds are linked into it
# (plugin.Local), not shipped as their own binaries.
RELEASE_BINARIES := obor
# SIGN is make release V=x.y.z's mode: 1 (the default) builds the release in its scratch worktree and holds there,
# before the tag, for the owner's make ship (signs the darwin binaries, notarizes, tags: scripts/release <v> --finish);
# SIGN=0 is the unsigned release, straight through to the tag.
SIGN ?= 1

.PHONY: build test conformance conformance-live trim-go-cache check check-affected check-compile check-retest check-race check-web check-release check-budget check-linux linux-image check-linux-machine linux-machine-image check-linux-terminal vulncheck deadcode deps upgrade-check release catalog ship publish clean web web-dev web-deps web-test web-e2e web-skill

# build writes OUT (obor; the kit's kinds are linked into it).
build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "-s -w -X obor/internal/version.Version=$(BUILD_VERSION)" -o $(OUT) ./cmd/obor

test:
	$(GO) test ./...

# The conformance suite (docs/research/agent-driver-deep-dive.md §6): tests/conformance, behind the conformance build tag so
# go test ./... and make check never run its checks (its stub MCP server and output writer are unit-tested there).
# KIND=herdr|claude|codex|opencode|agy|pi (default: all), TIER=static (default; no session, no model) or live (one throwaway
# herdr session per kind, agents started interactively; KEEP=1 keeps the scratch dir), TURN=1 (live: one model call
# per kind; pi's live tier makes its one tiny prompt on the cheapest Anthropic model either way), TERMINAL=hc|rex (live:
# the agent kinds start in a throwaway hc session or a Rex server instead, non-gating; pi runs there too, on the lab's
# pi-live model), GUARDS=1 (live, KIND=codex, TURN=1: the GUARD-codex rows alone, live_guard_codex.go). Prints PASS/FAIL/SKIP/WARN lines; exit 1 on a FAIL.
# Nightly runs TIER=static as a non-gating line (commands.conformance).
conformance:
	@KIND="$(KIND)" TIER="$(TIER)" TURN="$(TURN)" TERMINAL="$(TERMINAL)" $(GO) run -tags conformance ./tests/conformance

# conformance-live (commands.conformance_live, the nightly's non-gating line): claude, codex, opencode, agy and pi
# update themselves, so each one's live tier runs only when `<kind> --version` differs from the version its last green
# live run recorded (.obor/state/<kind>-live-version; a run with no passing row — red, or every row skipped — records
# nothing, so it runs again); opencode's tier gets CONF_OPENCODE_MODEL from the main checkout's agents.models, first
# opencode id. scripts/conformance-live ends in one line named for that command ("conformance_live: claude <v>
# unchanged, live tier skipped; codex <v> live tier: conformance: 9 pass, 0 fail, 0 skip, 0 warn; ..."; "live tier not
# recorded" stands in for a summary with no passing row), so the nightly shows it and not make's failed-recipe trailer.
conformance-live:
	@sh scripts/conformance-live

# trim-go-cache (commands.trim_go_cache) deletes every file in the Go build cache and prints
# "go cache: freed <size>, <size> left". The owner's decision (2026-11-08): the nightly empties the cache, not by age —
# at 18-25 GB every entry had been used within 48 h, so the 48 h trim freed nothing — and a slower first compile beats
# gigabytes on disk; -trimpath keeps one entry per package, not one per worktree (GOFLAGS above). It deletes the entry
# files, not the 00-ff directories or README: a Go command running beside it sees misses, not a missing cache directory.
trim-go-cache:
	@d=$$($(GO) env GOCACHE) || exit 1; \
	if [ ! -d "$$d" ]; then echo "go cache: freed 0 B, 0 B left"; exit 0; fi; \
	if stat -c %s "$$d" >/dev/null 2>&1; then st="stat -c %s"; else st="stat -f %z"; fi; \
	freed=$$(find "$$d" -type f ! -name README -exec $$st {} + 2>/dev/null | awk '{s+=$$1} END {printf "%.0f", s+0}'); \
	find "$$d" -type f ! -name README -exec rm -f {} +; \
	left=$$(find "$$d" -type f -exec $$st {} + 2>/dev/null | awk '{s+=$$1} END {printf "%.0f", s+0}'); \
	awk -v f="$$freed" -v l="$$left" 'function size(n) { if (n >= 1073741824) return sprintf("%.1f GiB", n/1073741824); \
	  if (n >= 1048576) return sprintf("%.1f MiB", n/1048576); if (n >= 1024) return sprintf("%.1f KiB", n/1024); \
	  return sprintf("%d B", n) } BEGIN { printf "go cache: freed %s, %s left\n", size(f), size(l) }'

# The merge gate (check: the full suite) and its per-merge tier (check-affected, commands.check_affected): check
# runs every step; check-affected runs tests/budget -missing first (a package with tests and no budget entry fails
# the lane with the -seed command that writes it, and an entry whose package is gone with the line to remove it; no test
# runs), then the kit's tools/affected list (go run: its -full globs, the files whose change forces the
# full suite, are the Makefile's) and then go test only, on
# the packages $OBOR_CHANGED_FILES affects; any doubt runs the full suite. The slot's check-compile already ran build,
# gofmt, vet and deadcode on the same commit, so the lane repeats none of them.
# One test split, not two tiers: a test that needs real I/O sits in a file with `//go:build
# integration`, and every gating or measuring check passes -tags integration, so a lane runs the whole suite of the
# affected packages. Nothing skips a test in a lane: there is no -short tier.
# A lane runs the full class check, importers included.
# Serve's lane step runs the class's tier in the task's lane. check-compile (commands.compile) is
# what serve's merge slot runs on each merge: build, gofmt, vet and deadcode, no go test. CHECK_CPUS (obor run and the
# gates export it: cores / checks.heavy_at_once) is go test -p. check and check-release start with GO_GATE: GOCACHE falls back to
# $TMPDIR when the default is not writable (a Codex sandbox), then build, gofmt, vet, the Linux builds and vet
# and the Windows vet (WINDOWS_PKGS below); every failure prints a
# line checks.output.failure matches (^FAIL). GO_CACHE is that GOCACHE selection alone (shared with check-retest and check-affected);
# check-web starts with GO_CACHE only; neither it nor check-affected runs gofmt, go vet or deadcode: the
# slot compiled the commit.
# The integration tag (owner 11-08): tests that need real I/O (real git, herdr's fake socket, a built binary) go
# in files with `//go:build integration`, and a worker's plain `go test ./<pkg>/...` leaves them out. Every check that
# gates or measures (check, check-affected, check-retest, check-web, check-release, vet, deadcode and
# tests/budget) passes -tags integration, so a tagged test keeps running wherever it gates. `make test` stays plain: it
# is the unit tests a worker runs, and a file with the integration tag is not one of them.
GO_CACHE = c=$$($(GO) env GOCACHE 2>/dev/null); \
	{ mkdir -p "$$c" && : > "$$c/.obor-probe" && rm -f "$$c/.obor-probe"; } 2>/dev/null || \
	  { GOCACHE="$${TMPDIR:-/tmp}/obor-go-build"; export GOCACHE; }
# WINDOWS_PKGS: the packages that pass `GOOS=windows go vet` today (over cmd/, internal/ and kinds/); the list
# only grows as packages become Windows-clean (docs/plan/windows-backlog.md).
WINDOWS_PKGS := ./internal/app/event ./internal/app/identity ./internal/app/layout ./internal/app/port \
	./internal/help ./internal/linestream ./internal/osnotify ./internal/progstatus ./internal/roles ./internal/selfexec \
	./internal/service ./internal/spec ./internal/store ./internal/sysproc ./internal/terminal
GO_GATE = $(GO_CACHE); \
	$(MAKE) -s build || { echo "FAIL make build"; exit 1; }; \
	f=$$(gofmt -l cmd internal tools kinds); test -z "$$f" || { echo "FAIL gofmt: $$(printf '%s\n' "$$f" | tr '\n' ' ')"; exit 1; }; \
	$(GO) vet -tags integration ./... || { echo "FAIL go vet"; exit 1; }; \
	tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; \
	for arch in amd64 arm64; do CGO_ENABLED=0 GOOS=linux GOARCH=$$arch $(GO) build -o "$$tmp/obor-linux-$$arch" ./cmd/obor || { echo "FAIL linux/$$arch build: GOOS=linux GOARCH=$$arch go build ./cmd/obor failed"; exit 1; }; done; \
	CGO_ENABLED=0 GOOS=linux $(GO) vet -tags integration ./... || { echo "FAIL linux vet: GOOS=linux go vet -tags integration ./... failed"; exit 1; }; \
	CGO_ENABLED=0 GOOS=windows $(GO) vet -tags integration $(WINDOWS_PKGS) || { echo "FAIL windows vet: GOOS=windows go vet failed"; exit 1; }
# check runs deadcode before its go test: a suite the nightly's retest turns green still runs the
# dead-code check at its commit, and the tests' summary stays the target's last line (the nightly reads it).
check:
	@$(GO_GATE); \
	$(MAKE) -s deadcode || { echo "FAIL deadcode"; exit 1; }; \
	rc=0; out=$$($(GO) test -count=1 -tags integration $${CHECK_CPUS:+-p $$CHECK_CPUS} ./... 2>&1) || rc=$$?; printf '%s\n' "$$out" >&2; \
	n=$$(printf '%s\n' "$$out" | grep -c '^ok' || true); f=$$(printf '%s\n' "$$out" | grep -c '^FAIL[[:space:]]' || true); \
	echo "go test: $$n pass, $$f fail"; test "$$rc" = 0 || exit "$$rc"

# AFFECTED_READS: the packages that read files outside a Go import (tools/affected -reads <glob>=<dirs>): a changed file
# matching a glob adds its packages to check-affected's list, beside the Go packages and their importers.
# TestOborKitReaders greps the .go files under the roots its table names for the surveyed paths (the four kit paths, the
# shared captures, the docs, .obor/config.json, .agents/hooks.json, macos/ and the kit files) and fails when a package
# reads one and its line lacks it, and when a listed package stopped. Per path:
#   skills/**        cmd/obor (skills_test.go: the skill texts, their frontmatter and the files they point to),
#                    internal/roles (roles.go: SkillFile, the skill file a role's start prompt names)
#   templates/**     cmd/obor (skills_test.go), internal/app (fetch.go, dispatch.go: the role texts and the job prompt),
#                    internal/config (validate_test.go: templates/config.example.json), internal/guard (session.go: the
#                    role text a session shows), internal/setup (init.go, agent.go: what setup copies into a project)
#   hooks/**         cmd/obor (plugin_wiring_test.go: hooks.json as the plugin registers it); internal/agents,
#                    internal/agents/plugin and internal/checks match only through the status value "hooks"
#                    (Caps.Status), the kind protocol's caps.hooks and the classification table's fixtures, and
#                    internal/launch through its agy hooks fixture, no path: listed so the survey needs no per-file
#                    exception
#   .claude-plugin/  cmd/obor (plugin_wiring_test.go, shim_test.go), internal/setup (plugin.go, oborinit.go: install's
#                    registration)
#   README.md        cmd/obor (skills_test.go), internal/help (help_test.go), internal/web (help_test.go, web.go: the
#                    /api/help intro and sections)
#   bin/obor         cmd/obor (plugin_wiring_test.go, shim_integration_test.go: the shim run as a script), internal/setup
#                    (githooks_integration_test.go: bin/* copied into a throwaway kit)
#   bin/checksums.txt, bin/release-url  cmd/obor (plugin_wiring_test.go copies bin/), internal/setup
#                    (githooks_integration_test.go copies bin/*)
#   githooks/**      internal/setup (the hook tests), cmd/obor (githooks_integration_test.go), internal/checks
#                    (scratch_integration_test.go: the kit's chain hooks in a scratch repo)
#   opencode/**      cmd/obor (plugin_test.go: the plugin's package dir and its package.json)
#   pi/**            cmd/obor (plugin_test.go: the extension's file)
#   internal/**      cmd/obor (skills_test.go: TestNoReferenceToARemovedSkill reads every non-test file under internal;
#                    main_test.go: internal/guard/testdata prompt files)
#   web/**           internal/web (types_test.go: web/src/client and web/src/lib and web/src/pages), tokens_test.go
#                    (web/src/app.css), dist_test.go (hashes all of web/ for internal/web/dist's source stamp)
#   tests/conformance/testdata/waits/**   internal/app (rig_dialog_ext_test.go), kinds/agy/kind (hook_test.go),
#                    kinds/claude/kind (wait_test.go), kinds/codex/kind (hook_test.go)
#   tests/conformance/testdata/question/** internal/launch (stopdialog_test.go), internal/web (e2e_test.go),
#                    kinds/agy/kind, kinds/claude/kind and kinds/opencode/kind (dialog_test.go)
#   tests/conformance/testdata/guard/**   kinds/codex/kind (guard_test.go)
#   web/src/lib/testdata/dialogs/**       internal/app (answer_ext_test.go), internal/launch (stopdialog_test.go),
#                    kinds/agy/kind, kinds/claude/kind, kinds/codex/kind and kinds/opencode/kind (dialog_test.go)
#   web/src/lib/testdata/questions/**     internal/app (answer_ext_test.go), kinds/claude/kind (screens_test.go)
#   web/src/lib/testdata/screens/**       kinds/claude/kind, kinds/codex/kind and kinds/opencode/kind (screens_test.go)
#   docs/agents/**   cmd/obor (skills_test.go), internal/app (fetch_test.go)
#   docs/state-model.md internal/app (messages_test.go)
#   docs/module-map.md internal/checks/treescan (modulemap_test.go)
#   docs/UPGRADE-v*.md internal/launch (upgrade.go)
#   AGENTS.md        cmd/obor (skills_test.go)
#   VERSION          cmd/obor (plugin_wiring_test.go, shim_hashook_integration_test.go), internal/launch (upgrade.go),
#                    internal/selfexec (selfexec.go), internal/setup (githooks_integration_test.go)
#   Makefile         cmd/obor (shim_integration_test.go), internal/checks/treescan (readers_test.go), tools/affected
#                    (main_test.go)
#   .agents/hooks.json kinds/agy/kind (hook_test.go)
#   .obor/config.json internal/checks (classify_test.go)
#   macos/obor.app/Contents/Info.plist internal/service (service_test.go)
#   tests/budget.json tests/budget (main.go: load, seeded)
#   **/*.go          internal/checks/treescan (boundary_test.go: TestNoKindLiterals, TestImportBoundaries and the other
#                    whole-tree scans; pkgstate_test.go, modulemap_test.go, foldwrite_test.go and readers_test.go in the
#                    same package: they read every .go file, or a package's .go files, without importing its package, so
#                    no Go import selects them: a change to any Go file runs them in the lane)
# tests/conformance, tests/release and tests/upgrade read kit files too, but those suites run as `make conformance`,
# check-release and upgrade-check, not check-affected. docs/** and AGENTS.md are merge.by_path.no_check (guard only):
# the doc paths above are read by the packages named here and a change to one runs no check while no_check names them.
# In .obor/config.json the web class must stay before go (internal/web/dist/** lies under internal/**) and the release
# class before readers (.claude-plugin/marketplace.json lies under readers' .claude-plugin/**), since the first class
# whose glob matches owns the file.
AFFECTED_READS := \
	-reads 'skills/**=cmd/obor,internal/roles' \
	-reads 'templates/**=cmd/obor,internal/app,internal/config,internal/guard,internal/setup' \
	-reads 'hooks/**=cmd/obor,internal/agents,internal/agents/plugin,internal/checks,internal/launch' \
	-reads '.claude-plugin/**=cmd/obor,internal/setup' \
	-reads 'README.md=cmd/obor,internal/help,internal/web' \
	-reads 'bin/obor=cmd/obor,internal/setup' \
	-reads 'bin/checksums.txt=cmd/obor,internal/setup' \
	-reads 'bin/release-url=cmd/obor,internal/setup' \
	-reads 'githooks/**=cmd/obor,internal/checks,internal/setup' \
	-reads 'opencode/**=cmd/obor' \
	-reads 'pi/**=cmd/obor' \
	-reads 'internal/**=cmd/obor' \
	-reads 'web/**=internal/web' \
	-reads 'tests/conformance/testdata/waits/**=internal/app,kinds/agy/kind,kinds/claude/kind,kinds/codex/kind' \
	-reads 'tests/conformance/testdata/question/**=internal/launch,internal/web,kinds/agy/kind,kinds/claude/kind,kinds/opencode/kind' \
	-reads 'tests/conformance/testdata/guard/**=kinds/codex/kind' \
	-reads 'web/src/lib/testdata/dialogs/**=internal/app,internal/launch,kinds/agy/kind,kinds/claude/kind,kinds/codex/kind,kinds/opencode/kind' \
	-reads 'web/src/lib/testdata/questions/**=internal/app,kinds/claude/kind' \
	-reads 'web/src/lib/testdata/screens/**=kinds/claude/kind,kinds/codex/kind,kinds/opencode/kind' \
	-reads 'docs/agents/**=cmd/obor,internal/app' \
	-reads 'docs/state-model.md=internal/app' \
	-reads 'docs/module-map.md=internal/checks/treescan' \
	-reads 'docs/UPGRADE-v*.md=internal/launch' \
	-reads 'AGENTS.md=cmd/obor' \
	-reads 'VERSION=cmd/obor,internal/launch,internal/selfexec,internal/setup' \
	-reads 'Makefile=cmd/obor,internal/checks/treescan,tools/affected' \
	-reads '.agents/hooks.json=kinds/agy/kind' \
	-reads '.obor/config.json=internal/checks' \
	-reads 'macos/obor.app/Contents/Info.plist=internal/service' \
	-reads 'tests/budget.json=tests/budget' \
	-reads '**/*.go=internal/checks/treescan'

# check-affected always runs TestImportBoundaries over ./internal/checks/treescan when its list lacks it (an empty list and the full suite included): an import break must fail the task that made it.
check-affected:
	@$(GO_CACHE); \
	GO="$(GO)" $(GO) run ./tests/budget -missing || exit 1; \
	pkgs=./...; \
	if a=$$($(GO) run ./tools/affected -full Makefile -full 'internal/testkit/**' -full 'internal/herdr/herdrtest/**' $(AFFECTED_READS)); then \
	  case "$$a" in \
	    "full: "*) echo "affected: full suite ($${a#full: })" ;; \
	    "") pkgs= ;; \
	    *) pkgs=$$(printf '%s' "$$a" | tr '\n' ' '); echo "affected: $$(printf '%s\n' "$$a" | grep -c .) package(s): $$pkgs" ;; \
	  esac; \
	else echo "affected: full suite (tools/affected failed)"; fi; \
	case " $$pkgs " in *'/internal/checks/treescan '*) ;; \
	  *) echo "boundary: TestImportBoundaries (./internal/checks/treescan)"; \
	     $(GO) test -count=1 -tags integration $${CHECK_CPUS:+-p $$CHECK_CPUS} -run '^TestImportBoundaries$$' ./internal/checks/treescan || exit 1 ;; \
	esac; \
	if [ -z "$$pkgs" ]; then echo "go test: 0 pass, 0 fail (no affected Go packages, go test skipped)"; else \
	  rc=0; out=$$($(GO) test -count=1 -tags integration $${CHECK_CPUS:+-p $$CHECK_CPUS} $$pkgs 2>&1) || rc=$$?; printf '%s\n' "$$out" >&2; \
	  n=$$(printf '%s\n' "$$out" | grep -c '^ok' || true); f=$$(printf '%s\n' "$$out" | grep -c '^FAIL[[:space:]]' || true); \
	  echo "go test: $$n pass, $$f fail"; test "$$rc" = 0 || exit "$$rc"; \
	fi

check-compile:
	@$(GO_GATE); \
	$(MAKE) -s deadcode || { echo "FAIL deadcode"; exit 1; }; \
	echo "compile: build, gofmt, vet, deadcode OK"

# check-retest (commands.retest): a red lane test's failing tests once more on the same tree, not
# the check's whole package tier: go test -run of $TESTS (the tests the run named, `^(A|B)$` — obor fills commands.retest's
# {tests}) on $OBOR_FAILED_PKGS (the packages it named), with GO_CACHE (an unwritable default cache falls back as the
# checks do), CHECK_CPUS as -p. The retry runs a test as it ran and still skips build, gofmt and vet. Green →
# the red was a flake; anything else (and a run with no names: no retest at all, the lane step) is red.
check-retest:
	@$(GO_CACHE); \
	rc=0; out=$$($(GO) test -count=1 -tags integration $${CHECK_CPUS:+-p $$CHECK_CPUS} -run "$$TESTS" $$OBOR_FAILED_PKGS 2>&1) || rc=$$?; printf '%s\n' "$$out" >&2; \
	n=$$(printf '%s\n' "$$out" | grep -c '^ok' || true); f=$$(printf '%s\n' "$$out" | grep -c '^FAIL[[:space:]]' || true); \
	echo "go test: $$n pass, $$f fail"; test "$$rc" = 0 || exit "$$rc"

# check-race (commands.race, the nightly's non-gating race line): the suite once under the race detector. Only a data
# race counts here: a test that fails on timing under -race's slowdown is the nightly check's business, not this
# line's, so the last line is the number of race reports and the exit is 1 only when there is one (the nightly then
# keeps the whole output, .obor/state/logs/nightly-race.log). A run in which no package ran (-race needs cgo off
# macOS; a build error) is itself a `race: ` line naming the failure, "the race build did not run (FAIL)", and exit 2,
# never "0 reports": the nightly's WARN line carries that line, not make's trailer. RACE_PKGS narrows it to a
# task's own package. A package's summary line is `ok<TAB><pkg>` or `FAIL<TAB><pkg>`; the tab is what tells it from a
# test's own output line (`FAIL obor serve dump …`).
RACE_PKGS ?= ./...
check-race:
	@$(GO_CACHE); \
	out=$$($(GO) test -race -count=1 -tags integration $${CHECK_CPUS:+-p $$CHECK_CPUS} $(RACE_PKGS) 2>&1) || true; printf '%s\n' "$$out" >&2; \
	ran=$$(printf '%s\n' "$$out" | grep -c -e '^ok' -e "^FAIL	" || true); \
	if [ "$$ran" = 0 ] || printf '%s\n' "$$out" | grep -q -e '\[build failed\]' -e '\[setup failed\]'; then echo "race: the race build did not run (FAIL)"; exit 2; fi; \
	n=$$(printf '%s\n' "$$out" | grep -c 'WARNING: DATA RACE' || true); \
	f=$$(printf '%s\n' "$$out" | grep -c "^FAIL	" || true); \
	echo "race: $$n data race report(s), $$f package(s) with failing tests under -race"; test "$$n" = 0

# check-web (merge.by_path.rules "web"): the page's checks, with GO_CACHE as the other lane checks (the slot's
# check-compile compiled the commit). `go test ./internal/web` is the page's Go side: TestDistFresh (the committed
# internal/web/dist was built from web/ as it is now), types_test (web/src/client/types.ts against the JSON the page
# reads) and TestPageIsEmbedded (the embedded build). Then the page's own suite — make web-test: svelte-check and
# Vitest — runs against web/node_modules linked from the machine's one prepared copy for web/package-lock.json
# (scripts/web-deps; `make web-deps` builds the copy once per lockfile, with the network). A gate worktree never ran
# npm ci, so a lockfile with no prepared copy is the script's SKIP line and the suite does not run: never a red.
check-web:
	@$(GO_CACHE); \
	rc=0; out=$$($(GO) test -count=1 -tags integration $${CHECK_CPUS:+-p $$CHECK_CPUS} ./internal/web 2>&1) || rc=$$?; printf '%s\n' "$$out" >&2; \
	n=$$(printf '%s\n' "$$out" | grep -c '^ok' || true); f=$$(printf '%s\n' "$$out" | grep -c '^FAIL[[:space:]]' || true); \
	echo "go test: $$n pass, $$f fail"; test "$$rc" = 0 || exit "$$rc"; \
	sh scripts/web-deps link; d=$$?; \
	case $$d in \
	  0) $(MAKE) -s web-test || { echo "FAIL web-test"; exit 1; }; echo "web-test: check and Vitest OK" ;; \
	  3) ;; \
	  *) echo "FAIL web-deps exited $$d"; exit "$$d" ;; \
	esac

# check-release: obor-kit's own release tooling (merge.by_path.rules "release"): the Makefile's check, release and publish
# targets and its page targets (scripts/web-deps), scripts/release, scripts/ship, scripts/publish
# and install.sh, each against fixture repos in a temp dir (tests/release, beside tests/upgrade). A change to what they
# test (merge.by_path.rules "release": Makefile, scripts/**, install.sh, RELEASING.md, .claude-plugin/marketplace.json,
# tests/release/**) runs them; tests/release is behind `//go:build release`, so the merge's `go test ./...` leaves it out
# and this target, scripts/release and the nightly's check_release command are where it runs; integration is the
# gate's tag. No deadcode step: its fixture scripts are the tree's, not a package's API.
check-release:
	@$(GO_GATE); \
	rc=0; out=$$($(GO) test -count=1 -tags release,integration $${CHECK_CPUS:+-p $$CHECK_CPUS} ./tests/release 2>&1) || rc=$$?; printf '%s\n' "$$out" >&2; \
	n=$$(printf '%s\n' "$$out" | grep -c '^ok' || true); f=$$(printf '%s\n' "$$out" | grep -c '^FAIL[[:space:]]' || true); \
	echo "go test: $$n pass, $$f fail"; test "$$rc" = 0 || exit "$$rc"

# check-budget (commands.check_budget, the nightly's non-gating budget line): every package with tests runs once
# at GOMAXPROCS=2 with a counting git wrapper first on PATH and a private TMPDIR (tests/budget), and its wall time and
# git processes are compared with tests/budget.json. One "FAIL budget: <pkg> <metric> <got> > <max>" per breach (git
# processes, a failed run, a missing entry, the TMPDIR's leftovers); a package over its wall-time cap is a
# "WARN budget: <pkg> full_s <got> > <max>" line, and only a failure reddens the line. A green run prints
# "budget OK: N packages", with how many warned, after its warning lines. The nightly runs it on a quiet machine, so
# its numbers are comparable; a git_procs budget is raised only by an owner line in docs/decisions.md and lowered by
# any task that gets under it (docs/plan/test-suite-rework.md §3), and a full_s cap any task may adjust with the
# measurement in its report. Seed it with `GO="$(GO)" $(GO) run ./tests/budget -seed` for the whole file, or
# `GO="$(GO)" $(GO) run ./tests/budget -seed <pkg>...` for the entries it names (an import path, a relative path or a
# pattern: -seed resolves them through go list), every other entry unchanged, so the task that adds a package seeds
# that package alone. The seed writes tests/budget.json itself (a shell
# redirect would truncate it before -seed read the caps).
check-budget:
	@$(GO_CACHE); \
	GO="$(GO)" $(GO) run ./tests/budget

# linux-image builds the local guest image check-linux runs in (scripts/check-linux image,
# scripts/Containerfile.linux: golang at go.mod's toolchain plus git, jq, make, procps and dbus, a non-root
# user and the module cache prefilled from go.mod, the pinned deadcode included). It is the one command here
# that uses the network, once per fingerprint: the image name carries the toolchain and a fingerprint of
# go.mod, go.sum, the deadcode pin and the Containerfile, so a change to any of them builds a new one.
linux-image:
	@sh scripts/check-linux image

# check-linux runs CGO_ENABLED=0 make check in a fresh container from that image (scripts/check-linux check)
# with an init that reaps orphans (--init), as the image's non-root user, on a copy of the working tree
# copied in (never a mount of the repo, no .git), in a private HOME with no host sockets, no ~/.obor, no credentials and no network. It ends in one
# summary line (check-linux: ...) or a FAIL check-linux line, and removes its container either way. With no
# image for the current fingerprint it is the one SKIP check-linux line, never a red.
check-linux:
	@sh scripts/check-linux check

# linux-machine-image builds the local machine image check-linux-machine runs in (scripts/check-linux
# machine-image, scripts/Containerfile.linux-machine: the linux-image base plus systemd,
# libpam-systemd and dbus-user-session, the /sbin/init link, the machine masks, multi-user.target and
# an empty /etc/machine-id, the same non-root user and module cache). It is the one command here that
# uses the network, once per fingerprint: the image name carries the toolchain and a fingerprint of
# go.mod, go.sum, the deadcode pin and its Containerfile, so a change to any of them builds a new one.
linux-machine-image:
	@sh scripts/check-linux machine-image

# check-linux-machine runs CGO_ENABLED=0 go test -tags integration in a fresh Container Machine from
# that image (scripts/check-linux machine, --home-mount none: no host mount, no host sockets, no
# credentials), with linger enabled for the image's user, as that user with XDG_RUNTIME_DIR set for
# its session, on a copy of the working tree copied in (never a mount of the repo, no .git), on
# the packages whose tests need a user manager or a session bus. A skipped test there fails the run
# and is named in its FAIL line. It ends in one summary line (check-linux-machine: ...) or a FAIL
# check-linux-machine line, and deletes its machine either way. With no image for the current
# fingerprint it is the one SKIP check-linux-machine line, never a red.
check-linux-machine:
	@sh scripts/check-linux machine

# check-linux-terminal runs the agent-free hc or rex tiers in a fresh Container Machine from the machine
# image (scripts/check-linux terminal, TERMINAL=hc or rex, --home-mount none: no host mount, no host
# sockets, no credentials), with linger enabled for the image's user, as that user with XDG_RUNTIME_DIR set
# for its session. The terminal's pinned release (hc 0.1.23 or Rex 1.0.1) is fetched on this Mac once
# (checked against its manifest's pinned sha256), copied in and installed to the user's ~/.local/bin; then
# make conformance TIER=live KIND=<terminal>, make conformance TIER=live KIND=keys TERMINAL=<terminal> and,
# for hc, the internal/hc integration tests run in the guest on a copy of the working tree
# (never a mount of the repo, no .git). It ends in one summary line (check-linux-terminal: <terminal>
# <pass/fail/skip/warn counts>) or a FAIL check-linux-terminal line, and deletes its machine either way.
# With no image for the current fingerprint it is the one SKIP check-linux-terminal line, never a red.
check-linux-terminal:
	@TERMINAL="$(TERMINAL)" sh scripts/check-linux terminal

# vulncheck (commands.check_milestone): the nightly's pinned govulncheck, through make so it carries GOFLAGS=-trimpath.
vulncheck:
	$(GO) run golang.org/x/vuln/cmd/govulncheck@v1.9.0 ./...

# deadcode (commands.compile, check and the nightly's deadcode_test): pinned; the module cache comes before the proxy,
# so a warm cache needs no network (a Codex sandbox has none). Test support (herdrtest, hctest, testkit,
# herdrapptest) is excepted: its functions are the test files'.
# -tags conformance,release,integration:
# tests/conformance's main and tests/release are behind those tags, and their untagged files (conformance's report.go)
# are reached only from them; integration is the gate's tag too, so a tagged file is analysed as it is tested.
# DEADCODE_TEST=1 adds -test: the test files' functions are roots too, so a test helper no test calls is dead code;
# the nightly runs it.
deadcode:
	@out=$$(GOPROXY="file://$$($(GO) env GOMODCACHE)/cache/download,$$($(GO) env GOPROXY)" $(GO) run golang.org/x/tools/cmd/deadcode@v0.52.0 $(if $(DEADCODE_TEST),-test) -tags conformance,release,integration ./...) || exit $$?; \
	out=$$(printf '%s\n' "$$out" | grep -v -e '/herdrtest/' -e '/hctest/' -e '/testkit/' -e '/herdrapptest/'); \
	if [ -n "$$out" ]; then printf '%s\n' "$$out"; exit 1; fi; \
	[ -z "$(DEADCODE_TEST)" ] || echo "deadcode_test: no unreachable function (the test files included)"

# upgrade-check: a project made by the previous release survives this build installed over it. The previous
# release is the shipped catalog's newest x.y.z below VERSION (PREV=x.y.z another; the check's fixture needs a spec's
# Model:, so a release before v0.23 fails it): the shipped catalog is origin/main's bin/checksums.txt, the one users
# have, and HEAD's when there is no origin/main. Its binary is the kit's cache
# (~/.obor/bin, fetched with curl and checked against bin/checksums.txt when missing); the new build is dist/obor; the
# steps are the sh blocks of docs/UPGRADE-v<x.y>.md. The check is tests/upgrade's TestUpgradeCheck: a failure names
# its step and the output. scripts/release runs it before the tag.
upgrade-check:
	@$(MAKE) -s build || { echo "FAIL make build"; exit 1; }; \
	OBOR_UPGRADE_CHECK=1 OBOR_UPGRADE_PREV="$(PREV)" $(GO) test -count=1 -tags integration -run '^TestUpgradeCheck$$' ./tests/upgrade || \
	  { echo "FAIL upgrade check (above: the step that failed and its output)"; exit 1; }; \
	echo "upgrade check: OK"

# deps warms the module cache an offline machine needs (`make deadcode` with GOPROXY=file://…): after a go.mod change
# run it once with network. `make build` alone warms only what it compiles, and deadcode loads every package.
deps:
	$(GO) mod download

# release: with V=x.y.z the lead's one command (scripts/release: the version commit and full check on the loop's branch,
# the scratch worktree with marketplace obor-kit and the four binaries (obor, per platform); with SIGN=1, the default,
# it holds there for the owner's make ship, which signs them and finishes (scripts/release <v> --finish: the catalog
# taken again, the tag, the catalog committed on the branch and main fast-forwarded to it); SIGN=0 goes straight on to
# the tag); without V it writes only the local release files: the build, then the catalog (below). DRY=1 (with V)
# prints the steps and changes nothing. The owner's next command: ship.
release:
ifeq ($(strip $(V)),)
	@plugin=$$(sed -n 's/.*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' .claude-plugin/plugin.json | head -n 1); \
	[ "$$plugin" = "$(VERSION)" ] || { \
	  echo "FAIL .claude-plugin/plugin.json version $$plugin != VERSION $(VERSION): make them match (the plugin version keys Claude's cache dir, so a mismatch serves the old copy)" >&2; \
	  exit 1; }
	mkdir -p dist bin
	for bin in $(RELEASE_BINARIES); do \
	  for goos in $(GOOS_LIST); do \
	    for goarch in $(GOARCH_LIST); do \
	      name="$$bin-$(VERSION)-$$goos-$$goarch"; \
	      CGO_ENABLED=0 GOOS=$$goos GOARCH=$$goarch $(GO) build -trimpath -ldflags "-s -w -X obor/internal/version.Version=v$(VERSION)" -o "dist/$$name" ./cmd/obor || exit $$?; \
	    done; \
	  done; \
	done
	@$(MAKE) --no-print-directory catalog
else
	@SIGN="$(SIGN)" sh scripts/release "$(V)" $(if $(DRY),--dry-run)
endif

# catalog writes bin/checksums.txt from the release files as they are now: the shipped catalog's lines (origin/main's;
# HEAD's when there is no origin/main) but this version's, plus the sums of dist/<binary>-$(VERSION)-<os>-<arch>.
# make release (no V) runs it after the build; scripts/release <v> --finish runs it again in the scratch worktree
# once make ship has signed the darwin binaries (a signature changes their bytes). The sums are
# scripts/release-lib.sh's sha256 helper carried inline: a lone Makefile copy runs this target too, with no
# scripts/ beside it.
catalog:
	mkdir -p dist bin
	: > dist/checksums.tmp
	for bin in $(RELEASE_BINARIES); do \
	  for goos in $(GOOS_LIST); do \
	    for goarch in $(GOARCH_LIST); do \
	      file="dist/$$bin-$(VERSION)-$$goos-$$goarch"; \
	      if command -v shasum > /dev/null 2>&1; then s256=$$(shasum -a 256 "$$file"); \
	      elif command -v sha256sum > /dev/null 2>&1; then s256=$$(sha256sum "$$file"); \
	      else echo "FAIL sha256: neither shasum nor sha256sum on PATH: install one to hash $$file" >&2; exit 1; fi || exit $$?; \
	      printf '%s  %s\n' "$${s256%% *}" "$$file" >> dist/checksums.tmp || exit $$?; \
	    done; \
	  done; \
	done
	{ git show origin/main:bin/checksums.txt 2> /dev/null || cat bin/checksums.txt; } | \
	  awk -v version="$(VERSION)" '!index($$2, "-" version "-") { print }' > dist/checksums.old.tmp
	cat dist/checksums.old.tmp dist/checksums.tmp | LC_ALL=C sort -k2,2 > dist/checksums.sorted.tmp
	mv dist/checksums.sorted.tmp bin/checksums.txt
	rm -f dist/checksums.tmp dist/checksums.old.tmp

# ship is the owner's one command after make release V=x.y.z (scripts/ship): a held (signed) release first signed,
# notarized and tagged (scripts/sign, scripts/release --finish); then push main up to the release (its
# `checksums: vx.y.z` commit, not main's tip) and the tag, publish the GitHub release, install the kit; each step is
# skipped when it is already done. It runs in the main checkout on its own branch (no checkout of main).
ship:
	@sh scripts/ship "$(VERSION)"

# publish is outward-facing and explicit: after `make release`, committing bin/checksums.txt and tagging, `make publish`
# uploads exactly the four binaries of v$(VERSION) (obor, per platform), each checked against the tag's catalog (scripts/publish; --verify-tag:
# no tag, no upload). The platform list there is literal, so GOOS_LIST/GOARCH_LIST overrides do not change it.
publish:
	@sh scripts/publish "$(VERSION)"

clean:
	rm -rf dist

# web builds obor web's page (web/, Svelte) into internal/web/dist, which the binary embeds: run it before every
# commit that touches web/ and commit dist/ with it (internal/web's TestDistFresh fails on a stale build). web-deps
# prepares the machine's node_modules copy for this lockfile with npm ci --ignore-scripts (the one command that uses the
# network; a warm npm cache needs none) and links it into web/.
web: web-deps
	cd web && npm run check && npm test && npm run build

# web-dev serves the page from web/ with hot reload on http://127.0.0.1:5173, its /api proxied to a running obor web
# (OBOR_WEB, default http://127.0.0.1:6267). It needs web-deps as `make web` does.
web-dev: web-deps
	cd web && npm run dev

# web-deps prepares the machine's one web/node_modules copy for web/package-lock.json (scripts/web-deps prepare: npm ci
# --ignore-scripts, the network once per lockfile, and that Playwright version's Chromium install once when its build
# is missing from the browser cache) and links it into this worktree's web/. check-web and web-e2e link it
# themselves; a lockfile with no prepared copy is a SKIP line, never a red.
web-deps:
	@sh scripts/web-deps prepare
	@sh scripts/web-deps link

# web-test is the page's own tests (Vitest) and type check, in a worktree whose web/node_modules is in place (check-web
# links it; make web-deps prepares it).
web-test:
	cd web && npm run check && npm test

# web-e2e is the page's browser tests (web/e2e, Playwright's Chromium, after the page is built): the built
# page (internal/web/dist) and obor web's handlers with serve and the terminal scripted (internal/web/e2e_test.go, built
# behind the e2e tag by web/e2e/setup.ts). web/node_modules comes from scripts/web-deps link; a lockfile with no
# prepared copy is that script's SKIP line, not a red. Before the suite, scripts/web-deps chromium checks the prepared
# Playwright's Chromium build is in the browser cache (PLAYWRIGHT_BROWSERS_PATH or the default): missing is the
# SKIP web-e2e line naming make web-deps, never a download here (the nightly never downloads; make web-deps installs
# the build once, with the network). The nightly runs it (commands.web_e2e, a non-gating nightly.also_run command).
web-e2e:
	@sh scripts/web-deps link; d=$$?; \
	case $$d in \
	  0) sh scripts/web-deps chromium; c=$$?; \
	     case $$c in \
	       0) cd web && GO="$(GO)" npm run e2e ;; \
	       3) ;; \
	       *) echo "FAIL web-deps exited $$c"; exit "$$c" ;; \
	     esac ;; \
	  3) ;; \
	  *) echo "FAIL web-deps exited $$d"; exit "$$d" ;; \
	esac

# web-skill copies the ui-sdk skill of the installed @ui-sdk/core (web/node_modules, after make web) into
# .agents/skills/ui-sdk: run it after a version bump of the @ui-sdk pins and commit the skill with them.
web-skill:
	test -d web/node_modules/@ui-sdk/core/skills/ui-sdk
	rm -rf .agents/skills/ui-sdk
	cp -R web/node_modules/@ui-sdk/core/skills/ui-sdk .agents/skills/ui-sdk
