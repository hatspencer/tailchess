#!/bin/sh
# Install tchess on Linux or macOS in one line:
#
#   curl -fsSL https://github.com/hatspencer/tailchess/raw/main/install.sh | sh
#
# The URL is the raw-file URL of this script on the default branch of the repository. Its shape
# depends on where the repository is hosted; the common forms are
#   https://<host>/<owner>/<repo>/raw/<branch>/install.sh
#   https://<host>/<owner>/<repo>/-/raw/<branch>/install.sh
#   https://<host>/<owner>/<repo>/raw/branch/<branch>/install.sh
#   https://<raw-content-host>/<owner>/<repo>/<branch>/install.sh
# Open the file in the host's web view and use its "raw" link to be sure.
#
# Like `tchess update`, this shallow-clones the repository, builds it with the clone's own
# ./build.sh inside Docker or Podman, and runs the new binary's `install`, which puts it in
# ~/.tchess and links ~/.local/bin/tchess. It needs git and a running container engine, nothing
# else; no Go toolchain. Run it again to upgrade.
#
# A tool that publishes release binaries sets RELEASES_DEFAULT below (and Releases in
# internal/app/identity.go, to the same address). A plain install then downloads this machine's
# binary, checks it against the release's SHA256SUMS and runs its `install`: no git, no
# container. A branch, a tag or a commit (TCHESS_REF, TCHESS_COMMIT) is still built from source.
#
# Options and environment knobs: see usage() below, or pipe into `sh -s -- --help`.
#
# Everything runs from `main` on the very last line, so a download cut short defines at most
# a few functions and runs nothing.
set -eu

REPO_DEFAULT=https://github.com/hatspencer/tailchess.git
RELEASES_DEFAULT=
DEFAULT_BRANCH=main
BINARY=tchess

# Set by main and the steps it runs; cleanup reads TMP.
TMP=
REPO=
REF=
KIND=
FOLLOW=
EXPECT=
ENGINE=
RELEASES=
FETCHER=
SUM=

usage() {
  cat <<EOF
Install, upgrade or remove tchess (Linux and macOS).

  curl -fsSL <url-of-install.sh> | sh                     install, or upgrade in place
  curl -fsSL <url-of-install.sh> | sh -s -- --uninstall   remove it (asks before deleting)
  curl -fsSL <url-of-install.sh> | sh -s -- --help        this text

Requirements: git, and Docker or Podman with a running daemon/machine. tchess is built from
source inside a container; no Go toolchain is needed. Where tchess has release binaries
(TCHESS_RELEASES below), a plain install downloads one instead and needs only curl or wget.

Environment:
  TCHESS_REF=<ref>         branch, tag or commit to install. Default: the branch this machine
                           already follows (after 'tchess update -b'), else $DEFAULT_BRANCH.
  TCHESS_COMMIT=<hash>     the commit you expect; the install stops if what was fetched is not
                           it. On its own it also selects that commit.
  TCHESS_REPO=<url>        clone from a fork or a mirror ($REPO_DEFAULT).
  TCHESS_RELEASES=<url>    where the files of the latest release are
                           (${RELEASES_DEFAULT:-none: tchess is built from source}).
  TCHESS_FROM_SOURCE=1     build from source although there is a release.
  TCHESS_CONTAINER_ENGINE  engines to try, in order (default: "docker podman").
  TCHESS_PREFIX            install directory (default: ~/.tchess).
  TCHESS_BIN_DIR           where the tchess link goes (default: ~/.local/bin).
  TCHESS_ALLOW_ROOT=1      allow running as root (not recommended).
  NO_COLOR=1               no colour in the output.

Shell rc files are not edited for PATH: if the link directory is not on your PATH, you are
told the line to add.
EOF
}

# --- output ---------------------------------------------------------------------------------

# Colour only on a terminal, never when NO_COLOR is set (https://no-color.org) or TERM=dumb,
# so a log file or a CI transcript carries no escape codes.
C_BOLD=
C_DIM=
C_RED=
C_GREEN=
C_OFF=

init_colors() {
  if [ -z "${NO_COLOR:-}" ] && [ -t 1 ] && [ -t 2 ] && [ "${TERM:-dumb}" != dumb ]; then
    esc=$(printf '\033')
    C_BOLD="${esc}[1m"
    C_DIM="${esc}[2m"
    C_RED="${esc}[31m"
    C_GREEN="${esc}[32m"
    C_OFF="${esc}[0m"
  fi
}

step() { printf '%s==>%s %s\n' "$C_BOLD" "$C_OFF" "$*"; }
ok() { printf '%s ok%s %s\n' "$C_GREEN" "$C_OFF" "$*"; }
note() { printf '%snote:%s %s\n' "$C_DIM" "$C_OFF" "$*"; }

fail() {
  printf '%serror:%s %s\n' "$C_RED" "$C_OFF" "$1" >&2
  shift
  for line in "$@"; do
    printf '       %s\n' "$line" >&2
  done
  exit 1
}

# --- cleanup --------------------------------------------------------------------------------

cleanup() {
  if [ -n "$TMP" ] && [ -d "$TMP" ]; then
    # Go writes parts of its caches read-only, and rm -rf cannot unlink from a directory it
    # may not write to.
    chmod -R u+w "$TMP" 2>/dev/null || true
    rm -rf "$TMP"
  fi
}

# --- checks ---------------------------------------------------------------------------------

check_platform() {
  case "$(uname -s)" in
    Linux | Darwin) ;;
    *) fail "tchess runs on Linux and macOS only, not $(uname -s)." ;;
  esac
  # Checked here, before a clone and an image pull, rather than discovered by build.sh later.
  case "$(uname -m)" in
    x86_64 | amd64 | arm64 | aarch64) ;;
    *) fail "unsupported CPU architecture $(uname -m): tchess builds for amd64 and arm64." ;;
  esac
  [ -n "${HOME:-}" ] && [ -d "$HOME" ] || fail "HOME is not set to a directory; the install lives under it."
}

check_user() {
  if [ "$(id -u)" = 0 ] && [ "${TCHESS_ALLOW_ROOT:-}" != 1 ]; then
    fail "refusing to run as root." \
      "tchess installs into your own home directory and needs no privileges; as root it would" \
      "install into root's home instead. Run this as your own user, or set TCHESS_ALLOW_ROOT=1."
  fi
}

check_git() {
  command -v git >/dev/null 2>&1 && return 0
  fail "git is not installed; the installer clones the source with it." \
    "Install git with your system's package manager (for example apt, dnf, pacman, zypper or" \
    "brew; on macOS 'xcode-select --install' also provides it), then run this again."
}

# find_engine takes the first engine that is installed AND whose daemon answers `info`: an
# installed Docker with a stopped daemon is common on a laptop, and probing is what lets the
# search fall through to a working Podman. build.sh and the binary use the same variable.
find_engine() {
  tried=
  for candidate in ${TCHESS_CONTAINER_ENGINE:-docker podman}; do
    command -v "$candidate" >/dev/null 2>&1 || continue
    tried="$tried $candidate"
    if "$candidate" info >/dev/null 2>&1; then
      ENGINE=$candidate
      return 0
    fi
  done
  if [ -n "$tried" ]; then
    fail "found$tried, but no running container engine answered." \
      "Start it and run this again: the Docker service or Docker Desktop, or 'podman machine start'" \
      "on macOS. If Docker runs but 'docker info' says permission denied, your user cannot reach" \
      "its socket; use Podman, or ask your administrator for access to Docker."
  fi
  fail "no container engine: tchess is built inside Docker or Podman, and neither is installed." \
    "Install one of them (Podman needs no daemon on Linux; on macOS either runs in a VM)," \
    "start it, and run this again. Override the search with TCHESS_CONTAINER_ENGINE."
}

# --- what to install ------------------------------------------------------------------------

prefix_dir() { echo "${TCHESS_PREFIX:-$HOME/.$BINARY}"; }

is_hex() {
  case "$1" in
    *[!0-9a-fA-F]* | '') return 1 ;;
  esac
  [ ${#1} -ge 7 ] && [ ${#1} -le 64 ]
}

# resolve_ref decides REF (what to fetch), KIND (branch, tag, commit or default) and FOLLOW
# (the branch the install records, empty for the default branch).
resolve_ref() {
  REF=${TCHESS_REF:-}
  EXPECT=${TCHESS_COMMIT:-}
  if [ -n "$EXPECT" ] && ! is_hex "$EXPECT"; then
    fail "TCHESS_COMMIT=$EXPECT is not a commit hash (7 to 64 hex digits)."
  fi
  from_record=
  if [ -z "$REF" ] && [ -n "$EXPECT" ]; then
    REF=$EXPECT
  fi
  if [ -z "$REF" ]; then
    # A machine that follows another branch (after `tchess update -b`) keeps following it:
    # re-running the installer to upgrade must not silently move it back to the default.
    branch_file="$(prefix_dir)/.branch"
    if [ -f "$branch_file" ]; then
      REF=$(sed -n '1p' "$branch_file" | tr -d '[:space:]')
      from_record=1
    fi
  fi
  if [ -z "$REF" ] || [ "$REF" = "$DEFAULT_BRANCH" ]; then
    REF=
    KIND=default
    FOLLOW=
    return 0
  fi

  # Ask the remote what the name is. A branch is asked for by its full ref, so a tag of the
  # same name cannot answer for it.
  if ! found=$(git ls-remote "$REPO" "refs/heads/$REF" "refs/tags/$REF" 2>/dev/null); then
    fail "cannot reach $REPO." \
      "Check the network and the URL (TCHESS_REPO). A private repository needs credentials" \
      "that work without a prompt, for example an SSH URL with a loaded key."
  fi
  case "$found" in
    *"refs/heads/$REF"*)
      KIND=branch
      FOLLOW=$REF
      if [ -n "$from_record" ]; then
        note "keeping the branch this install follows: $REF (TCHESS_REF=$DEFAULT_BRANCH returns to $DEFAULT_BRANCH)"
      fi
      ;;
    *"refs/tags/$REF"*)
      KIND=tag
      FOLLOW=
      ;;
    *)
      if is_hex "$REF"; then
        KIND=commit
        FOLLOW=
      elif [ -n "$from_record" ]; then
        fail "this install follows the branch $REF, which no longer exists on $REPO." \
          "Run again with TCHESS_REF=$DEFAULT_BRANCH (or another branch) to choose a new one."
      else
        fail "$REPO has no branch or tag named $REF, and it is not a commit hash."
      fi
      ;;
  esac
}

# --- the install ----------------------------------------------------------------------------

fetch() {
  src=$1
  case "$KIND" in
    default) step "fetching $REPO" ;;
    *) step "fetching $REPO ($KIND $REF)" ;;
  esac
  case "$KIND" in
    default)
      git clone --quiet --depth 1 "$REPO" "$src"
      ;;
    branch | tag)
      git clone --quiet --depth 1 --branch "$REF" "$REPO" "$src"
      ;;
    commit)
      git init --quiet "$src"
      git -C "$src" remote add origin "$REPO"
      # Most servers serve a full hash directly; an abbreviated one, or a server that refuses
      # unadvertised objects, needs the whole history to find it.
      if git -C "$src" fetch --quiet --depth 1 origin "$REF" 2>/dev/null; then
        git -C "$src" -c advice.detachedHead=false checkout --quiet --detach FETCH_HEAD
      else
        git -C "$src" fetch --quiet --tags origin '+refs/heads/*:refs/remotes/origin/*' ||
          fail "could not fetch from $REPO."
        git -C "$src" -c advice.detachedHead=false checkout --quiet --detach "$REF" 2>/dev/null ||
          fail "commit $REF is not in $REPO."
      fi
      verify_prefix "$(git -C "$src" rev-parse HEAD)" "$REF" ||
        fail "asked for commit $REF but checked out $(git -C "$src" rev-parse HEAD)."
      ;;
  esac
}

# verify_prefix reports whether the full hash $1 starts with the (possibly short) hash $2.
verify_prefix() {
  full=$(printf '%s' "$1" | tr '[:upper:]' '[:lower:]')
  want=$(printf '%s' "$2" | tr '[:upper:]' '[:lower:]')
  case "$full" in
    "$want"*) return 0 ;;
  esac
  return 1
}

verify_commit() {
  src=$1
  head=$(git -C "$src" rev-parse HEAD)
  if [ -n "$EXPECT" ]; then
    verify_prefix "$head" "$EXPECT" ||
      fail "fetched commit $head, but TCHESS_COMMIT expects $EXPECT." \
        "Nothing was installed. The ref moved, or the source is not what you expected."
    ok "commit $head matches TCHESS_COMMIT"
  else
    ok "commit $(git -C "$src" rev-parse --short HEAD)"
  fi
}

build_and_install() {
  src=$1
  step "building with $ENGINE (the first build pulls the Go image and the modules)"
  # The clone's own build.sh builds the binary and runs its `install -f`, so the install logic
  # is always the version being installed. The environment tells that installer which commit
  # and branch it came from (FOLLOW empty means the default branch, and clears an old record).
  # stdin is this very script when it arrives through a pipe; nothing below may read it.
  (
    cd "$src" &&
      TCHESS_CONTAINER_ENGINE=$ENGINE \
        TCHESS_INSTALL_VERSION=$(git rev-parse --short HEAD) \
        TCHESS_INSTALL_BRANCH=$FOLLOW \
        sh ./build.sh install </dev/null
  ) || fail "the build or the install failed (output above); any previous install is unchanged."
}

after_install() {
  bin_dir=${TCHESS_BIN_DIR:-$HOME/.local/bin}
  case "$KIND" in
    tag | commit)
      note "installed $KIND $REF. 'tchess update' moves to the latest $DEFAULT_BRANCH; turn off" \
        "automatic updates in tchess's settings if you want to stay on this $KIND."
      ;;
  esac
  case ":${PATH:-}:" in
    *":$bin_dir:"*)
      ok "done: run ${C_BOLD}tchess${C_OFF}"
      ;;
    *)
      # Printed, never written into a shell rc file: which file and which syntax is the user's
      # call, and an installer that edits dotfiles is one people stop trusting. One line: the
      # installer above may already have said it at length.
      # The literal $PATH is meant: it is the line the user pastes.
      # shellcheck disable=SC2016
      printf '%s ok%s done. %s is not on your PATH: add  export PATH="%s:$PATH"  to your shell profile,\n    or run %s directly.\n' \
        "$C_GREEN" "$C_OFF" "$bin_dir" "$bin_dir" "$(prefix_dir)/tchess"
      ;;
  esac
}

# --- the install from a release --------------------------------------------------------------

# wants_release: a release is the default branch's build. Someone who names a ref, expects a
# commit or follows a branch asks for source that no release holds.
wants_release() {
  [ -n "$RELEASES" ] || return 1
  [ "${TCHESS_FROM_SOURCE:-}" != 1 ] || return 1
  [ -z "${TCHESS_REF:-}" ] && [ -z "${TCHESS_COMMIT:-}" ] || return 1
  branch_file="$(prefix_dir)/.branch"
  if [ -f "$branch_file" ]; then
    followed=$(sed -n '1p' "$branch_file" | tr -d '[:space:]')
    [ -z "$followed" ] || [ "$followed" = "$DEFAULT_BRANCH" ] || return 1
  fi
  return 0
}

find_fetcher() {
  if command -v curl >/dev/null 2>&1; then
    FETCHER=curl
  elif command -v wget >/dev/null 2>&1; then
    FETCHER=wget
  else
    fail "neither curl nor wget is installed; the installer downloads the release with one of them." \
      "Install one, or set TCHESS_FROM_SOURCE=1 to build from source with git and a container engine."
  fi
  if command -v sha256sum >/dev/null 2>&1; then
    SUM="sha256sum"
  elif command -v shasum >/dev/null 2>&1; then
    SUM="shasum -a 256"
  else
    fail "neither sha256sum nor shasum is installed; the download cannot be checked." \
      "Nothing was installed. Set TCHESS_FROM_SOURCE=1 to build from source instead."
  fi
}

# download fetches $1/$2 into the file $3. Neither program reads stdin.
download() {
  case "$FETCHER" in
    curl) curl -fsSL -o "$3" "$1/$2" ;;
    *) wget -q -O "$3" "$1/$2" ;;
  esac || fail "could not download $1/$2." \
    "Check the network and the address (TCHESS_RELEASES). Nothing was installed." \
    "TCHESS_FROM_SOURCE=1 builds from source instead."
}

install_release() {
  # https only: the checksum comes from the same place as the binary. Plain http is accepted
  # for this machine, for a test or a local mirror.
  case "$RELEASES" in
    https://* | http://127.0.0.1:* | http://127.0.0.1/* | http://localhost:* | http://localhost/*) ;;
    *) fail "the release address $RELEASES is not an https URL; nothing is downloaded from it." ;;
  esac
  RELEASES=${RELEASES%/}
  find_fetcher
  case "$(uname -s)" in
    Darwin) os=darwin ;;
    *) os=linux ;;
  esac
  case "$(uname -m)" in
    arm64 | aarch64) arch=arm64 ;;
    *) arch=amd64 ;;
  esac
  asset="$BINARY-$os-$arch"
  if [ -x "$(prefix_dir)/$BINARY" ]; then
    step "upgrading the install in $(prefix_dir)"
  fi

  mkdir -p "$HOME/.cache"
  TMP=$(mktemp -d "$HOME/.cache/$BINARY-install.XXXXXX")
  trap cleanup EXIT
  trap 'exit 130' INT TERM HUP

  step "downloading $asset from $RELEASES"
  download "$RELEASES" COMMIT "$TMP/COMMIT"
  download "$RELEASES" SHA256SUMS "$TMP/SHA256SUMS"
  download "$RELEASES" "$asset" "$TMP/$BINARY"

  released=$(sed -n '1p' "$TMP/COMMIT" | tr -d '[:space:]')
  is_hex "$released" || fail "$RELEASES/COMMIT does not hold a commit hash. Nothing was installed."
  want=$(awk -v n="$asset" '{ f = $2; sub(/^\*/, "", f); if (f == n) { print $1; exit } }' "$TMP/SHA256SUMS")
  [ -n "$want" ] || fail "the release has no checksum for $asset. Nothing was installed."
  # $SUM is two words on macOS, deliberately split.
  # shellcheck disable=SC2086
  got=$($SUM "$TMP/$BINARY" | awk '{ print $1 }')
  [ "$got" = "$want" ] ||
    fail "the checksum of $asset does not match SHA256SUMS: the download is damaged or was replaced." \
      "Nothing was installed."
  ok "commit $(printf '%s' "$released" | cut -c1-12), checksum matches"

  chmod +x "$TMP/$BINARY"
  # The downloaded binary installs itself, as a built one does. stdin is this very script when
  # it arrives through a pipe; nothing below may read it.
  (
    cd "$TMP" &&
      TCHESS_INSTALL_VERSION=$(printf '%s' "$released" | cut -c1-12) \
        TCHESS_INSTALL_BRANCH='' \
        "./$BINARY" install -f </dev/null
  ) || fail "the install failed (output above); any previous install is unchanged."
  KIND=default
  after_install
}

install_tool() {
  RELEASES=${TCHESS_RELEASES:-$RELEASES_DEFAULT}
  if wants_release; then
    install_release
    return 0
  fi
  check_git
  find_engine
  REPO=${TCHESS_REPO:-$REPO_DEFAULT}
  resolve_ref
  if [ -x "$(prefix_dir)/$BINARY" ]; then
    step "upgrading the install in $(prefix_dir)"
  fi

  # Under $HOME, not $TMPDIR: colima, Lima and Rancher Desktop share only $HOME with their VM,
  # and a clone outside it mounts into the build container as an empty directory.
  mkdir -p "$HOME/.cache"
  TMP=$(mktemp -d "$HOME/.cache/$BINARY-install.XXXXXX")
  trap cleanup EXIT
  # A signal becomes an exit, so the EXIT trap removes the scratch clone.
  trap 'exit 130' INT TERM HUP

  fetch "$TMP/src"
  verify_commit "$TMP/src"
  build_and_install "$TMP/src"
  after_install
}

# uninstall delegates to the installed binary's own `purge`, which knows every file it made and
# asks before deleting configuration. Its answers come from the terminal, never from stdin,
# which is this script when piped; without a terminal it is not run at all.
uninstall_tool() {
  bin="$(prefix_dir)/$BINARY"
  if [ ! -x "$bin" ]; then
    bin=$(command -v "$BINARY" 2>/dev/null || true)
  fi
  [ -n "$bin" ] && [ -x "$bin" ] ||
    fail "tchess is not installed here (looked in $(prefix_dir) and on PATH)."
  if ! (: </dev/tty) 2>/dev/null; then
    fail "uninstalling asks for confirmation, and there is no terminal to ask on." \
      "Run '$bin purge' in a terminal instead."
  fi
  step "running $bin purge"
  "$bin" purge </dev/tty
}

main() {
  action=install
  for arg in "$@"; do
    case "$arg" in
      --uninstall) action=uninstall ;;
      -h | --help) action=help ;;
      *)
        init_colors
        fail "unknown argument: $arg (try --help; when piped: sh -s -- --help)"
        ;;
    esac
  done
  init_colors
  if [ "$action" = help ]; then
    usage
    return 0
  fi
  # Credential prompts would read the piped script as the answer, or hang; fail instead.
  GIT_TERMINAL_PROMPT=0
  export GIT_TERMINAL_PROMPT
  check_platform
  check_user
  case "$action" in
    uninstall) uninstall_tool ;;
    *) install_tool ;;
  esac
}

main "$@"
