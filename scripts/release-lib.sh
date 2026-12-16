# release-lib.sh: what scripts/release, scripts/ship, scripts/sign and scripts/publish prove about a release,
# sourced by all of them. Needs $tag (v<version>) for its tag checks. POSIX sh.

# The release's files: obor (the kit's agent kinds are linked into it), one per platform,
# dist/<binary>-<version>-<os>-<arch> and the asset of that name on the GitHub release.
binaries="obor"
platforms="darwin-arm64 darwin-amd64 linux-arm64 linux-amd64"

# release_assets <version>: the release's asset names, one per line: each binary's four platforms, obor's first.
release_assets() {
  for b in $binaries; do
    for pl in $platforms; do
      echo "$b-$1-$pl"
    done
  done
}

# asset_count: how many assets a release has.
asset_count() { release_assets 0 | grep -c .; }

# sha256 <file>: the file's sha256 hex digest alone: shasum -a 256 when present, else sha256sum (the standard tool
# on Linux, where shasum is often absent); with neither on PATH, one FAIL line naming both and a non-zero return.
# The digest is the tool output's first field, taken with shell builtins alone, so no awk or cut is needed.
sha256() {
  if command -v shasum > /dev/null 2>&1; then
    s256_out=$(shasum -a 256 "$1") || return 1
  elif command -v sha256sum > /dev/null 2>&1; then
    s256_out=$(sha256sum "$1") || return 1
  else
    echo "FAIL sha256: neither shasum nor sha256sum on PATH: install one to hash $1" >&2
    return 1
  fi
  printf '%s\n' "${s256_out%% *}"
}

# version_lines <version>: the lines of the catalog on stdin that name one of the version's files (dist/<asset>), in
# their order.
version_lines() {
  awk -v v="$1" -v bins="$binaries" 'BEGIN { n = split(bins, b, " ") }
    { for (i = 1; i <= n; i++) if (index($2, "dist/" b[i] "-" v "-") == 1) { print; next } }'
}

# version_lt <a> <b>: version a (x.y.z) is below version b, comparing the parts numerically (false for anything that is
# not x.y.z, both sides: a prerelease or malformed tag never becomes the changelog baseline).
version_lt() {
  awk -v a="$1" -v b="$2" 'BEGIN {
    if (a !~ /^[0-9]+\.[0-9]+\.[0-9]+$/ || b !~ /^[0-9]+\.[0-9]+\.[0-9]+$/) exit 1
    split(a, x, "."); split(b, y, ".")
    for (i = 1; i <= 3; i++) if (x[i] + 0 != y[i] + 0) exit (x[i] + 0 < y[i] + 0) ? 0 : 1
    exit 1
  }'
}

# tag_notes: the release notes at the tag (docs/releases/v<version>.md), empty when the tag has no such file.
tag_notes() {
  git show "$tag:docs/releases/v${tag#v}.md" 2> /dev/null || true
}

# tag_notes_problem <notes>: why <notes> (tag_notes at $tag) is not a release's notes (empty when it is): something but
# whitespace, so the body publish sends gh is not empty. scripts/publish and scripts/release refuse the same way.
tag_notes_problem() {
  [ -n "$(printf '%s' "$1" | tr -d '[:space:]')" ] ||
    echo "no docs/releases/v${tag#v}.md at $tag: write the release notes (a summary line, then - **Name:** bullets) and commit them on main before the tag"
}

# main_neutral <path>: a path main may change after a tag without making it stale: docs (docs/, any *.md outside
# the shipped instructions) and the release's own bookkeeping on main (bin/checksums.txt, the copy-back commit).
# Shipped instructions (skills/, templates/) are never neutral, whatever their extension: the tag ships them.
main_neutral() {
  case $1 in
    skills/* | templates/*) return 1 ;;
    docs/* | *.md | bin/checksums.txt) return 0 ;;
  esac
  return 1
}

# tag_neutral <path>: a path the tag's own commit may change on top of its source parent: the catalog. Its
# .claude-plugin/marketplace.json may change only in the top-level name (tag_market_problem).
tag_neutral() {
  case $1 in
    bin/checksums.txt) return 0 ;;
  esac
  return 1
}

# market_flip: stdin's marketplace.json with its one "name": "obor-kit-dev" set to "name": "obor-kit" (main's dev name
# to the name users install), nothing else touched; fails, printing nothing, unless that string is there exactly once.
# v0.17.2 replaced every "name" and so renamed the plugin entry too.
market_flip() {
  awk -v re='"name"[[:space:]]*:[[:space:]]*"obor-kit-dev"' '
    { lines[NR] = $0; s = $0; while (match(s, re)) { n++; s = substr(s, RSTART + RLENGTH) } }
    END {
      if (n != 1) exit 1
      for (i = 1; i <= NR; i++) { l = lines[i]; sub(re, "\"name\": \"obor-kit\"", l); print l }
    }'
}

# market_problem <market> <source market> <plugin name> <where>: why the marketplace.json text <market> is not a
# release's (empty when it is): it parses, its top-level name is obor-kit, its plugin entry's name is <plugin name>
# (plugin.json's), and it is <source market> (main's) with only the top-level name flipped (market_flip).
market_problem() {
  printf '%s\n' "$1" | jq -e 'type == "object"' > /dev/null 2>&1 || { echo "at $4 does not parse as a JSON object"; return 0; }
  mk_name=$(printf '%s\n' "$1" | jq -r '.name | strings' 2> /dev/null) || mk_name=
  [ "$mk_name" = obor-kit ] || { echo "name at $4 is '$mk_name', want obor-kit"; return 0; }
  mk_plug=$(printf '%s\n' "$1" | jq -r '[.plugins[]?.name | tostring] | join(",")' 2> /dev/null) || mk_plug=
  [ -n "$3" ] && [ "$mk_plug" = "$3" ] ||
    { echo "plugin name at $4 is '$mk_plug', want '$3' (.claude-plugin/plugin.json's name)"; return 0; }
  mk_flip=$(printf '%s\n' "$2" | market_flip) ||
    { echo "at $4: its source has no single \"name\": \"obor-kit-dev\" to compare with"; return 0; }
  [ "$mk_flip" = "$1" ] || echo "at $4 differs from its source's in more than the top-level name"
}

# tag_market_problem: market_problem for the tag's marketplace.json against its source parent's (tag_source), the
# plugin name from the tag's plugin.json (empty when the tag's marketplace is right).
tag_market_problem() {
  mk_base=$(tag_source)
  [ -n "$mk_base" ] || { echo "at $tag has no source parent to compare with"; return 0; }
  market_problem "$(git show "$tag:.claude-plugin/marketplace.json" 2> /dev/null)" \
    "$(git show "$mk_base:.claude-plugin/marketplace.json" 2> /dev/null)" \
    "$(git show "$tag:.claude-plugin/plugin.json" 2> /dev/null | jq -r '.name | strings' 2> /dev/null)" "$tag"
}

# require_tag_market: the tag's marketplace.json is right (tag_market_problem), or the run stops naming why.
require_tag_market() {
  mk_problem=$(tag_market_problem)
  [ -z "$mk_problem" ] || fail ".claude-plugin/marketplace.json $mk_problem"
}

# tag_source: the tag's source parent: its commit's first parent, the version commit it was built from (empty when none).
tag_source() {
  git rev-parse -q --verify "$tag^{commit}^1" 2> /dev/null || true
}

# tag_extra: the paths the tag's own commit changes beyond tag_neutral ones and a marketplace.json that differs from its
# source's only in the top-level name (empty when it changes only those).
tag_extra() {
  base=$(tag_source)
  [ -n "$base" ] || { echo "everything (its commit has no parent)"; return 0; }
  extra=
  for f in $(git diff --name-only "$base" "$tag"); do
    if [ "$f" = .claude-plugin/marketplace.json ] && [ -z "$(tag_market_problem)" ]; then continue; fi
    tag_neutral "$f" || extra="${extra:+$extra, }$f"
  done
  echo "$extra"
}

# tag_predates [<tip>]: what <tip> (default HEAD) has past the tag's source parent beyond main_neutral paths (empty when
# nothing): the first-parent commits that bring it, as task ids (task_id) or short shas; a difference no such commit
# explains is named by its paths.
tag_predates() {
  base=$(tag_source)
  [ -n "$base" ] || return 0
  changes_since main_neutral "$base" "${1:-HEAD}"
}

# task_id <sha>: the task id the commit's subject names as a landed task, "Merge T-<n>: …" (merge.style merge) or
# "T-<n>: …" (merge.style squash); empty when it names none.
task_id() {
  git log -1 --format=%s "$1" | sed -n 's/^\(Merge \)\{0,1\}\(T-[0-9][0-9]*[a-z]*\):.*/\2/p'
}

# changes_since <neutral> <base> <tip>: what <tip> has past <base> in paths the function <neutral> does not accept
# (empty when nothing), named as tag_predates names it: the first-parent commits that bring it, as task ids
# (task_id) or short shas, or the paths when no such commit explains it.
changes_since() {
  neutral=$1
  base=$2
  tip=$3
  stale=
  for f in $(git diff --name-only "$base" "$tip"); do
    $neutral "$f" || stale="${stale:+$stale, }$f"
  done
  [ -n "$stale" ] || return 0
  ids=
  for sha in $(git log --first-parent --reverse --format=%H "$base..$tip"); do
    code=
    for f in $(git diff --name-only "$sha^1" "$sha"); do
      $neutral "$f" || { code=1; break; }
    done
    [ -n "$code" ] || continue
    id=$(task_id "$sha")
    [ -n "$id" ] || id=$(git rev-parse --short "$sha")
    ids="${ids:+$ids, }$id"
  done
  echo "${ids:-$stale}"
}

# require_fresh_tag [<tip>]: the tag is a release commit on top of the version commit, and <tip> has nothing past that
# commit but docs and bookkeeping. <tip> is HEAD by default (scripts/release, at tag time); scripts/ship passes the
# checksums: v<version> commit: merges on main after it belong to the next release. A tag is never moved, so
# either refusal's fix is a new patch version.
require_fresh_tag() {
  extra=$(tag_extra)
  [ -z "$extra" ] || fail "$tag's commit changes $extra, not only its catalog and marketplace name: release a new patch version"
  predates=$(tag_predates "${1:-HEAD}")
  [ -z "$predates" ] || fail "$tag predates $predates: release a new patch version"
}

# The signed release's darwin files: make ship signs them (scripts/sign), and scripts/release --finish tags only
# signed ones. One predicate owns the check, for scripts/sign's skip and recheck and scripts/release's require_signed.

# sign_id: the identifier the darwin files are signed with (docs/decisions.md 12-11).
sign_id=dev.foksa.obor

# signed_file <file>: the file verifies as signed (codesign --verify --strict) with the identifier $sign_id (the
# Identifier= line codesign -dv prints).
signed_file() {
  codesign --verify --strict "$1" > /dev/null 2>&1 || return 1
  [ "$(codesign -dv "$1" 2>&1 | sed -n 's/^Identifier=//p' | head -n 1)" = "$sign_id" ]
}

# The obor app: one thin bundle (macos/), signed once (scripts/sign app) and held in the tree. Its identifier is
# its own, not $sign_id: the binaries keep theirs.

# app_dir: the app bundle's path in the kit tree.
app_dir=macos/obor.app

# app_id: the identifier the app is signed with, from its CFBundleIdentifier.
app_id=dev.foksa.obor.app

# team_id <file>: the TeamIdentifier codesign -dv prints for the file or bundle (empty when it prints none).
team_id() {
  codesign -dv "$1" 2>&1 | sed -n 's/^TeamIdentifier=//p' | head -n 1
}

# signed_app <app>: the app verifies (codesign --verify --strict) with the identifier $app_id (the Identifier=
# line codesign -dv prints). One predicate for scripts/sign app's done evidence and scripts/release's guard.
signed_app() {
  codesign --verify --strict "$1" > /dev/null 2>&1 || return 1
  [ "$(codesign -dv "$1" 2>&1 | sed -n 's/^Identifier=//p' | head -n 1)" = "$app_id" ]
}

# The held build of a signed release: make release builds it in the scratch worktree and stops before the tag;
# make ship signs it and finishes it (scripts/release --finish). Both decide "a fresh held build" with build_done.

# scratch_path: where the release's scratch worktree lives: this repo's own git dir, so two checkouts releasing the same
# version never share a path. git prints the common dir relative to the cwd in a plain checkout; pwd -P gives the
# physical path, the way git worktree list prints the worktrees it holds.
scratch_path() {
  sp_common=$(git rev-parse --git-common-dir) || return 1
  sp_common=$(cd "$sp_common" && pwd -P) || return 1
  echo "$sp_common/obor-release-${tag#v}"
}

# scratch_listed: git's worktree list has the scratch path ($scratch) for this repo.
scratch_listed() {
  git worktree list --porcelain | awk -v p="$scratch" '
    /^worktree / { if (substr($0, 10) == p) found = 1 }
    END { exit !found }'
}

# scratch_admin: the scratch worktree's own admin dir in this repo's git dir (git worktree remove deletes it with
# the worktree), where the build's marker lives.
scratch_admin() {
  git -C "$scratch" rev-parse --absolute-git-dir 2> /dev/null
}

# build_neutral <path>: a path that may change after a held build without making it stale: main_neutral (docs but
# shipped instructions, bin/checksums.txt) but this release's notes (docs/releases/v<version>.md) and guide
# (docs/UPGRADE-v<x.y>.md): the tag ships them.
build_neutral() {
  bn_v=${tag#v}
  case $1 in
    "docs/releases/$tag.md" | "docs/UPGRADE-v${bn_v%.*}.md") return 1 ;;
  esac
  main_neutral "$1"
}

# held_build: the scratch worktree is this repo's and holds a finished build: its marker (obor-built, written once
# `make release` in it succeeded) and the release's four files. Fresh or not: build_done says that.
held_build() {
  [ -e "$scratch" ] && scratch_listed || return 1
  hb_adm=$(scratch_admin) || return 1
  [ -f "$hb_adm/obor-built" ] || return 1
  for hb_a in $(release_assets "${tag#v}"); do
    [ -f "$scratch/dist/$hb_a" ] || return 1
  done
}

# build_stale: what HEAD has past the held build's commit beyond build_neutral paths (empty when nothing), named as
# changes_since names it.
build_stale() {
  bs_src=$(git -C "$scratch" rev-parse -q --verify HEAD 2> /dev/null) || { echo "(no build commit in $scratch)"; return 0; }
  changes_since build_neutral "$bs_src" HEAD
}

# build_done: a fresh held build of HEAD: held_build, and HEAD has nothing past its commit beyond build_neutral paths.
# The files' bytes are not compared: make ship's signature changes the darwin ones, and --finish takes their sums again.
build_done() {
  held_build || return 1
  [ -z "$(build_stale)" ]
}
