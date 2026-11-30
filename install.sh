#!/bin/sh
# obor install: the kit at the newest release tag in ~/.obor/kits/<tag>, linked by ~/.obor/kit, then `obor version`
# from that tree once so the release binary is fetched and checksum-checked. Re-running this script is the upgrade.
# The new tree is installed beside the old one and its binary is fetched before the link moves to it, so a hook
# running during an install sees the old kit or the new one, never neither.
#
#   curl -fsSL https://raw.githubusercontent.com/foksa/obor-kit/main/install.sh | sh
#
# POSIX sh, also bash 3.2 on macOS: no bash-4 features. OBOR_KIT_REPO overrides the repository (tests, forks); paths come
# from HOME (the shim installs its binary under $HOME/.obor/bin).
set -eu

repo=${OBOR_KIT_REPO:-https://github.com/foksa/obor-kit.git}
home=${HOME:-}
if [ -z "$home" ]; then
  echo "FAIL HOME is not set" >&2
  exit 1
fi
kit="$home/.obor/kit"
kits="$home/.obor/kits"
bindir="$home/.local/bin"

stage=
cleanup() { [ -z "$stage" ] || rm -rf "$stage"; }
trap cleanup EXIT
trap 'exit 1' HUP INT TERM

fail() { echo "FAIL $*" >&2; exit 1; }

command -v git > /dev/null 2>&1 || fail "git not found: install git first"
[ ! -d "$bindir/obor" ] || fail "$bindir/obor is a directory: move it away, then re-run"

mkdir -p "$home/.obor" "$kits" "$bindir" || fail "cannot create $home/.obor and $bindir"

# The new tree beside the old one: a clone of the repo at the newest release tag, in the Makefile's BUILD_VERSION
# order (--sort=-v:refname). An existing kit supplies its objects, fetched from the repo first, so an upgrade is cheap.
stage="$home/.obor/.kit-new.$$"
[ ! -e "$stage" ] || rm -rf "$stage"
if [ -d "$kit/.git" ]; then
  git -C "$kit" fetch --quiet --tags "$repo" || fail "cannot fetch tags from $repo"
  git clone --quiet --local --no-checkout "$kit" "$stage" || fail "cannot clone $kit into $stage"
else
  git clone --quiet --no-checkout "$repo" "$stage" || fail "cannot clone $repo into $stage"
fi
git -C "$stage" remote set-url origin "$repo" || fail "cannot set origin in $stage"
tag=$(git -C "$stage" tag --list 'v*' --sort=-v:refname | head -n 1)
[ -n "$tag" ] || fail "no v* release tag in $repo"
git -C "$stage" checkout --quiet --detach "$tag" || fail "cannot check out $tag"

new="$kits/$tag"
if [ -f "$new/bin/obor" ] && [ -f "$new/VERSION" ]; then
  # This release is already beside the old kit (a re-run): keep that tree, its binary is checked below.
  rm -rf "$stage"
  stage=
else
  [ ! -e "$new" ] || rm -rf "$new"
  mv "$stage" "$new" || fail "cannot move the new kit to $new"
  stage=
fi

# The pinned binary, before the link moves: a hook running during the install still sees the old kit and its binary.
installed=$(cd "$new" && OBOR_NO_SELF_HOST=1 ./bin/obor version) || fail "obor version failed"
[ -n "$installed" ] || fail "obor version printed nothing"

# One rename of the link: the kit and the binary its VERSION names switch together. A kit installed before the
# versioned trees is moved beside them first.
old=
if [ -L "$kit" ]; then
  # The tree the link names, as it is written (our links are absolute), so the prune's "$kits" match holds.
  old=$(readlink "$kit" 2> /dev/null) || old=
  case "$old" in
    /*) ;;
    *) old=$(cd "$kit" 2> /dev/null && pwd -P) || old= ;;
  esac
elif [ -d "$kit" ]; then
  [ -f "$kit/VERSION" ] || fail "$kit has no VERSION: move it away, then re-run"
  ver=$(tr -d '[:space:]' < "$kit/VERSION") || ver=
  [ -n "$ver" ] || fail "$kit has an empty VERSION: move it away, then re-run"
  case "$ver" in
    *[!0-9A-Za-z._-]*) fail "$kit/VERSION '$ver' is not a version: move it away, then re-run" ;;
  esac
  old="$kits/v$ver"
  if [ -e "$old" ]; then
    rm -rf "$kit"
  else
    mv "$kit" "$old" || fail "cannot move $kit to $old"
  fi
elif [ -e "$kit" ]; then
  fail "$kit is not a directory: move it away, then re-run"
fi
swap="$home/.obor/.kit-link.$$"
rm -f "$swap"
ln -s "$new" "$swap" || fail "cannot link $swap to $new"
if mv -h "$swap" "$kit" 2> /dev/null; then
  :
elif mv -T "$swap" "$kit" 2> /dev/null; then
  :
else
  # Neither mv names "do not follow the target's symlink" (BSD -h, GNU -T): swap in two steps.
  ln -sfn "$new" "$kit" || fail "cannot link $kit to $new"
  rm -f "$swap"
fi

ln -sfn "$kit/bin/obor" "$bindir/obor" || fail "cannot link $bindir/obor"
case ":$PATH:" in
  *":$bindir:"*) ;;
  *) echo "export PATH=\"$bindir:\$PATH\"" ;;
esac

# The trees of earlier releases go once no link names them: this one and the one before it stay, the pair the binary
# cache keeps too (a rollback's tree and its binary).
for d in "$kits"/v*; do
  [ -d "$d" ] && [ ! -L "$d" ] || continue
  [ "$d" = "$new" ] || [ "$d" = "$old" ] || rm -rf "$d"
done

echo "obor installed: $installed (kit $kit at $tag)"
