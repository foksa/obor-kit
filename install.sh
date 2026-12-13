#!/bin/sh
# obor install: the kit at the newest release tag in ~/.obor/kits/<tag>, linked by ~/.obor/kit, then `obor version`
# from that tree once so the release binary is fetched and checksum-checked. Re-running this script is the upgrade.
# The fetched `obor version` must report the tag; another version stops the install, naming the cached file to remove
# and re-run, with the link unchanged.
# The new tree is installed beside the old one and its binary is fetched before the link moves to it, so a hook
# running during an install sees the old kit or the new one, never neither. A legacy directory at ~/.obor/kit is the
# one exception: it moves aside for the rename-plus-link that makes it a link, and the EXIT trap restores it if the
# install stops in between.
#
#   curl -fsSL https://raw.githubusercontent.com/foksa/obor-kit/main/install.sh | sh
#
# POSIX sh, also bash 3.2 on macOS: no bash-4 features. OBOR_KIT_REPO overrides the repository (tests, forks),
# OBOR_LSREGISTER overrides the lsregister tool's path (tests); paths come from HOME (the shim installs its binary
# under $HOME/.obor/bin).
set -eu

repo=${OBOR_KIT_REPO:-https://github.com/foksa/obor-kit.git}
lsregister=${OBOR_LSREGISTER:-/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister}
home=${HOME:-}
if [ -z "$home" ]; then
  echo "FAIL HOME is not set" >&2
  exit 1
fi
kit="$home/.obor/kit"
kits="$home/.obor/kits"
bindir="$home/.local/bin"

stage=
moved= # the legacy directory's path while ~/.obor/kit has no link (the EXIT trap puts it back)
drop=  # moved is a duplicate of a tree already beside the new one: removed once the link is in place
tmpbin=     # the fixed binary's temp name on darwin (the EXIT trap removes it when it is left behind)
tmpapp=     # the app bundle's temp name in ~/Applications on darwin (the EXIT trap removes it when it is left behind)
knowsfrom=  # darwin only: 1 when the checked release knows `from`
cleanup() {
  # Only while the link is not there: after it, $kit is the new tree's link and moving the old directory onto it
  # would land it inside that tree.
  if [ -n "$moved" ] && [ ! -e "$kit" ] && [ ! -L "$kit" ]; then
    mv "$moved" "$kit" 2> /dev/null || :
  fi
  [ -z "$stage" ] || rm -rf "$stage"
  [ -z "$tmpbin" ] || rm -f "$tmpbin"
  [ -z "$tmpapp" ] || rm -rf "$tmpapp"
}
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
# The staged tree's binary is the tag's release. A file under the release's cache name that is not it (a restored
# cache, a fork) is refused here, with the link unchanged: the message names that cached file, as bin/obor names it
# (~/.obor/bin/obor-<v>-<os>-<arch>, the platform from uname's values), so removing it and re-running fetches the
# release over the missing file.
reported=$(printf '%s\n' "$installed" | awk 'NR == 1 { print $2 }')
if [ "$reported" != "$tag" ]; then
  cached_os=$(uname -s | tr '[:upper:]' '[:lower:]')
  cached_arch=$(uname -m)
  case "$cached_arch" in
    x86_64|amd64) cached_arch=amd64 ;;
    arm64|aarch64) cached_arch=arm64 ;;
  esac
  fail "the cached binary $home/.obor/bin/obor-${tag#v}-$cached_os-$cached_arch reports '$reported', not $tag: remove it, then re-run the install; $kit is unchanged"
fi

# On darwin launchd starts the signed binary at a fixed path, ~/.obor/bin/obor: a release that knows `from` puts
# the checked release there by rename (a temp name in the same directory, then mv -f over it), never a write in
# place under a running signed file, and executable. The copy runs before anything moves ~/.obor/kit, so a
# failure leaves the old kit linked and `obor version` still reports the old version; a new relay with the old
# kit is safe, as `obor from <kit>` only execs that kit's shim. A release without `from` is kept off that path
# after the link moves (below). On linux the checked release goes to the same fixed path (the linux arm
# below): the launcher entry runs it as `from ~/.obor/kit web open`, so a click resolves the kit through
# `from` as a launchd job does.
case "$(uname -s | tr '[:upper:]' '[:lower:]')" in
  darwin)
    binarch=$(uname -m)
    case "$binarch" in
      x86_64|amd64) binarch=amd64 ;;
      arm64|aarch64) binarch=arm64 ;;
    esac
    srcbin="$home/.obor/bin/obor-${tag#v}-darwin-$binarch"
    tmpbin="$home/.obor/bin/.obor.$$"
    [ -x "$srcbin" ] || fail "cannot copy $srcbin to $tmpbin"
    # `obor from` with no args prints its usage line and exits where `from` is known, and
    # `unknown subcommand: from` where it is not: a cheap call that starts nothing and reads no stdin.
    from_out=$("$srcbin" from </dev/null 2>&1 || true)
    case "$from_out" in
      *"usage: obor from"*)
        knowsfrom=1
        rm -f "$tmpbin"
        cp "$srcbin" "$tmpbin" || fail "cannot copy $srcbin to $tmpbin"
        chmod 755 "$tmpbin" || fail "cannot make $tmpbin executable"
        mv -f "$tmpbin" "$home/.obor/bin/obor" || fail "cannot move $tmpbin to $home/.obor/bin/obor"
        ;;
    esac
    # The sealed thin app the tree holds (macos/obor.app) goes to ~/Applications, beside the fixed binary, for the
    # same release gate: only a release that knows `from` and a tree whose app is sealed. An app already there with
    # this bundle identifier and no difference is left untouched and unregistered; another vendor's obor.app stops
    # the install here, before the kit link moves; a missing or different one is copied to a temp name in
    # ~/Applications, the old one removed, the temp moved into place, then registered best effort (one line when
    # lsregister is missing). The EXIT trap removes a leftover temp.
    if [ -n "$knowsfrom" ] && [ -f "$new/macos/obor.app/Contents/_CodeSignature/CodeResources" ]; then
      appsdir="$home/Applications"
      srcapp="$new/macos/obor.app"
      destapp="$appsdir/obor.app"
      sameapp=
      if [ -e "$destapp" ] || [ -L "$destapp" ]; then
        if ! grep -qF 'dev.foksa.obor.app' "$destapp/Contents/Info.plist" 2> /dev/null; then
          fail "$destapp is not obor's: move it away, then re-run"
        fi
        if diff -rq "$srcapp" "$destapp" > /dev/null 2>&1; then
          sameapp=1
        fi
      fi
      if [ -z "$sameapp" ]; then
        mkdir -p "$appsdir" || fail "cannot create $appsdir"
        tmpapp="$appsdir/.obor.app.$$"
        rm -rf "$tmpapp"
        cp -R "$srcapp" "$tmpapp" || fail "cannot copy $srcapp to $tmpapp"
        rm -rf "$destapp" || fail "cannot remove $destapp"
        mv "$tmpapp" "$destapp" || fail "cannot move $tmpapp to $destapp"
        tmpapp=
        if [ -x "$lsregister" ]; then
          "$lsregister" -f "$destapp" > /dev/null 2>&1 || true
        else
          echo "obor: lsregister not found at $lsregister: $destapp is not registered"
        fi
      fi
    fi
    ;;
  linux)
    # The checked release at the fixed path is the launcher entry's program: a click runs it as
    # `from ~/.obor/kit web open`, so the kit resolves through `from`. The desktop entry and the icons
    # (linux/icons, made from macos/icon.svg) go under the XDG
    # data home; a desktop entry that is not obor's is left alone with one line, and a tree without the icons
    # (an older release) installs none. The desktop database and icon cache refresh best effort, for a
    # desktop that has the tools.
    binarch=$(uname -m)
    case "$binarch" in
      x86_64|amd64) binarch=amd64 ;;
      arm64|aarch64) binarch=arm64 ;;
    esac
    srcbin="$home/.obor/bin/obor-${tag#v}-linux-$binarch"
    tmpbin="$home/.obor/bin/.obor.$$"
    [ -x "$srcbin" ] || fail "cannot copy $srcbin to $tmpbin"
    rm -f "$tmpbin"
    cp "$srcbin" "$tmpbin" || fail "cannot copy $srcbin to $tmpbin"
    chmod 755 "$tmpbin" || fail "cannot make $tmpbin executable"
    mv -f "$tmpbin" "$home/.obor/bin/obor" || fail "cannot move $tmpbin to $home/.obor/bin/obor"
    tmpbin=
    datahome=${XDG_DATA_HOME:-$home/.local/share}
    appsdir="$datahome/applications"
    dest="$appsdir/dev.foksa.obor.desktop"
    mkdir -p "$appsdir" || fail "cannot create $appsdir"
    write_desktop=
    if [ -e "$dest" ] || [ -L "$dest" ]; then
      if sed -n '1p' "$dest" 2> /dev/null | grep -qF '# Written by obor'; then
        write_desktop=1
      else
        echo "obor: $dest is not obor's: left alone"
      fi
    else
      write_desktop=1
    fi
    if [ -n "$write_desktop" ]; then
      printf '%s\n' '# Written by obor: its install rewrites this file.' '[Desktop Entry]' 'Name=obor' "Exec=$home/.obor/bin/obor from $home/.obor/kit web open" 'Icon=dev.foksa.obor' 'Type=Application' 'Categories=Development;' 'StartupNotify=false' > "$dest" || fail "cannot write $dest"
    fi
    for size in 48 128 256 512; do
      srcicon="$new/linux/icons/hicolor/$size/apps/dev.foksa.obor.png"
      [ -f "$srcicon" ] || continue
      icondir="$datahome/icons/hicolor/$size/apps"
      mkdir -p "$icondir" || fail "cannot create $icondir"
      cp "$srcicon" "$icondir/dev.foksa.obor.png" || fail "cannot copy $srcicon to $icondir/dev.foksa.obor.png"
    done
    if command -v update-desktop-database > /dev/null 2>&1; then
      update-desktop-database "$appsdir" > /dev/null 2>&1 || true
    fi
    if command -v gtk-update-icon-cache > /dev/null 2>&1; then
      gtk-update-icon-cache -q "$datahome/icons/hicolor" > /dev/null 2>&1 || true
    fi
    ;;
esac

# One rename of the link: the kit switches to the new tree. A legacy checkout at ~/.obor/kit is moved aside
# first, and the trap puts it back if this shell stops before the link exists.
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
    # The version's tree is already beside the new one: the legacy directory moves aside, not away, until the link
    # exists, so the trap can put it back.
    moved="$home/.obor/.kit-old.$$"
    drop=1
    rm -rf "$moved"
    mv "$kit" "$moved" || fail "cannot move $kit aside"
  else
    moved=$old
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

# On darwin a release without `from` is kept off the fixed path (a fixed file from a newer install is removed):
# a plist starting `~/.obor/bin/obor from <kit>` exits at once on such a release, and with no file there
# launchd keeps the shim form. The removal runs after the link moves, so a failed link move leaves the old
# kit's relay file in place for its plists.
case "$(uname -s | tr '[:upper:]' '[:lower:]')" in
  darwin)
    if [ -z "$knowsfrom" ]; then
      rm -f "$home/.obor/bin/obor" || fail "cannot remove $home/.obor/bin/obor"
      echo "obor $tag has no 'from': launchd keeps the shim form"
    fi
    ;;
esac

# The link is in place: the migration is done, and a directory moved aside (a duplicate of a tree already beside the
# new one) can go. The gap with no ~/.obor/kit was the rename plus the link (microseconds, once per installation); the
# EXIT trap closes it when this shell stops, and only a SIGKILL or a power loss in between leaves it missing until a
# re-run.
if [ -n "$moved" ]; then
  [ -z "$drop" ] || rm -rf "$moved"
  moved=
  drop=
fi

ln -sfn "$kit/bin/obor" "$bindir/obor" || fail "cannot link $bindir/obor"
case ":$PATH:" in
  *":$bindir:"*) ;;
  *) echo "export PATH=\"$bindir:\$PATH\"" ;;
esac

# The trees of earlier releases: one goes once it is neither the link's target nor its previous target and its install
# is 14 days old (the tree's mtime; find counts whole 24-hour periods, so +13 is 14 days or more). A session that loaded
# an extension from a tree keeps running that tree until it restarts, so a younger tree stays beside the link: the next
# start of that agent runs ~/.obor/kit instead. A kept tree still has a shim: with its version's binary gone, the shim's
# no-binary rule denies a guarded tool with a repair hint, where a missing file would let a transport that reads a failed
# hook as allow pass the call.
for d in "$kits"/v*; do
  [ -d "$d" ] && [ ! -L "$d" ] || continue
  [ "$d" = "$new" ] || [ "$d" = "$old" ] && continue
  [ -n "$(find "$d" -prune -mtime +13 2> /dev/null)" ] || continue
  rm -rf "$d"
done

echo "obor installed: $installed (kit $kit at $tag)"
