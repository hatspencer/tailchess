#!/bin/sh
# Build, test or install tchess in a container, so no Go toolchain is needed on this machine.
#
#   ./build.sh build        static binary for this machine at ./tchess
#   ./build.sh install      build, then run ./tchess install -f (extra arguments go to install)
#   ./build.sh check        gofmt verification, go vet, go test, then go test -race
#   ./build.sh test [args]  go test only; arguments go to go test (default ./...)
#   ./build.sh lint         golangci-lint with .golangci.yml
#   ./build.sh dist         cross-compile dist/tchess-<os>-<arch> for Linux and macOS + SHA256SUMS
#                           + COMMIT: the files of a release, for a tool that publishes them
#   ./build.sh fmt          gofmt -w every source file
#   ./build.sh tidy         go mod tidy (the one command allowed to change go.mod and go.sum)
#   ./build.sh go <args>    a one-off go command, e.g. ./build.sh go test -run X ./internal/...
#   ./build.sh shell        a shell inside the build container (needs a terminal)
#   ./build.sh clean        remove ./tchess, dist/ and leftover build containers
#   ./build.sh help         this text
#
# The toolchain always runs in a pinned golang image as your own user, never a Go on PATH, so
# every machine that builds a commit builds the same program. Docker and Podman both work,
# Docker first. Overrides: TCHESS_CONTAINER_ENGINE (space-separated list of engines to try),
# TCHESS_GO_IMAGE, TCHESS_RACE_IMAGE, TCHESS_MODCACHE, TCHESS_GOCACHE, TCHESS_COMMIT,
# TCHESS_VERSION, TCHESS_DATE, TCHESS_BUILD_MEMORY and TCHESS_BUILD_CPUS (limits of the build
# container, for example 8g and 4; no limit when unset).
#
# This script is also the build half of `tchess update` and of install.sh: they clone the
# repository and run the clone's `sh ./build.sh build` (or `install`), expecting ./tchess in
# this directory afterwards. Keep that contract: dist_test.go pins it.
set -eu

# Everything below uses paths relative to the tree, whoever the caller is and wherever they
# stand: the updater runs this from inside a fresh clone, a developer from anywhere.
cd "$(dirname "$0")"

BINARY=tchess
MODULE=tailchess
# The package whose string variables the linker stamps; dist_test.go checks every -X below
# names a variable that really exists there, because -X on a missing name is silently ignored.
VERSION_PKG=$MODULE/internal/kit/version
PLATFORMS="darwin/arm64 darwin/amd64 linux/amd64 linux/arm64"

# Fully qualified with the registry: Podman enforcing short names would otherwise ask which
# registry "golang" means, and `tchess update` runs this with no terminal to answer on.
# alpine because it is a third of the size and nothing here needs more: git runs on the host
# and cgo is off.
IMAGE=${TCHESS_GO_IMAGE:-docker.io/library/golang:1.27-alpine}
# The race detector needs cgo, and the alpine image has no C compiler, so -race runs in the
# Debian image of the same Go release.
RACE_IMAGE=${TCHESS_RACE_IMAGE:-docker.io/library/golang:1.27}
# Pinned so that a lint result does not change underneath an unchanged tree.
LINT_VERSION=v2.14.0

# The usage text is the header comment above, so the two cannot disagree.
usage() {
  awk 'NR == 1 { next } /^#/ { sub(/^# ?/, ""); print; next } { exit }' "$0"
  exit "${1:-0}"
}

fail() {
  echo "error: $*" >&2
  exit 1
}

# --- container engine -----------------------------------------------------------------------

ENGINE=

# engine picks the first candidate that is installed AND answers `info`. Probing the daemon
# rather than only the executable matters: an installed Docker with a stopped daemon is the
# ordinary case on a laptop, and noticing it here is what makes the fall-through to a working
# Podman happen. The binary reads the same variable, so script and binary agree.
engine() {
  [ -n "$ENGINE" ] && return 0
  for candidate in ${TCHESS_CONTAINER_ENGINE:-docker podman}; do
    command -v "$candidate" >/dev/null 2>&1 || continue
    "$candidate" info >/dev/null 2>&1 || continue
    ENGINE=$candidate
    return 0
  done
  return 1
}

need_engine() {
  engine && return 0
  {
    echo "error: no usable container engine."
    echo "  Tried: ${TCHESS_CONTAINER_ENGINE:-docker podman}; none is installed with a running daemon."
    echo "  Install Docker or Podman and start it (for example 'podman machine start' on macOS,"
    echo "  or start the Docker service), then try again. A Go toolchain on PATH is never used."
  } >&2
  exit 1
}

# engine_id_flags keeps the build from writing files this user cannot delete. Docker runs the
# container as root by default, so --user is what stops root-owned files landing in the tree.
# Rootless Podman already maps this user to root inside the container, so --user there would
# pick a subuid the host user does not own; --userns=keep-id is its equivalent. Rootful
# Podman behaves like Docker.
engine_id_flags() {
  if [ "$ENGINE" = podman ] &&
    [ "$(podman info --format '{{.Host.Security.Rootless}}' 2>/dev/null)" = true ]; then
    echo "--userns=keep-id"
  else
    echo "--user $(id -u):$(id -g)"
  fi
}

# engine_mount_suffix relabels bind mounts for SELinux. Without it the mount succeeds and every
# read inside the container is denied. Podman always gets it (harmless where SELinux is off);
# Docker only when its daemon reports SELinux, because some Docker setups reject the option.
engine_mount_suffix() {
  case "$ENGINE" in
    podman) echo ":z" ;;
    *)
      case "$("$ENGINE" info --format '{{.SecurityOptions}}' 2>/dev/null)" in
        *selinux*) echo ":z" ;;
      esac
      ;;
  esac
}

# --- version stamp --------------------------------------------------------------------------

# Commit and dirty flag are read on the host: the container has no git. TCHESS_COMMIT wins,
# for a tree without .git (an exported tarball) or a caller that knows better.
commit() {
  if [ -n "${TCHESS_COMMIT:-}" ]; then
    echo "$TCHESS_COMMIT"
  else
    git rev-parse --short=12 HEAD 2>/dev/null || true
  fi
}

# Untracked files do not make a build dirty: a stray notes file is not a change to the program.
# Scoped to this directory, so a tool living in a subdirectory of a larger repository is not
# called dirty for edits elsewhere.
dirty() {
  if [ -z "${TCHESS_COMMIT:-}" ] &&
    [ -n "$(git status --porcelain --untracked-files=no -- . 2>/dev/null)" ]; then
    echo true
  else
    echo false
  fi
}

# The release label: the newest v* tag reachable from HEAD, or TCHESS_VERSION. Empty when the
# history has no tag, which the binary shows as no release rather than inventing one.
release() {
  if [ -n "${TCHESS_VERSION:-}" ]; then
    echo "$TCHESS_VERSION"
  else
    git describe --tags --match 'v[0-9]*' --abbrev=0 2>/dev/null || true
  fi
}

# The commit's own date in UTC, never the time of the build: the same commit then builds the
# same bytes anywhere, any day. TCHESS_DATE wins, like TCHESS_COMMIT.
commit_date() {
  if [ -n "${TCHESS_DATE:-}" ]; then
    echo "$TCHESS_DATE"
  else
    TZ=UTC git log -1 --format=%cd --date=format-local:%Y-%m-%dT%H:%M:%SZ \
      "${TCHESS_COMMIT:-HEAD}" -- 2>/dev/null || true
  fi
}

# -s -w drop the symbol and DWARF tables (smaller binary, nothing a user needs). An unknown
# commit is stamped empty, which the binary reports as "dev" rather than a made-up hash.
# Every stamped value is a single word (a hash, a tag, a date), so none needs quoting here.
ldflags() {
  echo "-s -w -X $VERSION_PKG.Commit=$(commit) -X $VERSION_PKG.Dirty=$(dirty)" \
    "-X $VERSION_PKG.Version=$(release) -X $VERSION_PKG.Date=$(commit_date)"
}

host_target() {
  os=$(uname -s | tr '[:upper:]' '[:lower:]')
  case "$os" in
    linux | darwin) ;;
    *) fail "unsupported OS $os (Linux and macOS only)" ;;
  esac
  case "$(uname -m)" in
    x86_64 | amd64) arch=amd64 ;;
    arm64 | aarch64) arch=arm64 ;;
    *) fail "unsupported architecture $(uname -m) (amd64 and arm64 only)" ;;
  esac
  echo "$os/$arch"
}

# --- caches ---------------------------------------------------------------------------------

# Caches live under $HOME, outside the tree: VM-backed engines (colima, Lima, Rancher Desktop)
# share only $HOME with their VM, and Go writes the module cache read-only, which would make an
# update's scratch clone undeletable if the cache sat inside it. Shared by every checkout and
# every update clone, so a warm machine builds with no network and an update compiles only
# what changed.
CACHE_ROOT=$HOME/.cache/go-container

# The host's own module cache when it has one, so a machine with Go installed elsewhere is
# warm from the first build.
modcache() {
  if [ -n "${TCHESS_MODCACHE:-}" ]; then
    echo "$TCHESS_MODCACHE"
  elif [ -n "${GOMODCACHE:-}" ] && [ -d "$GOMODCACHE" ]; then
    echo "$GOMODCACHE"
  elif [ -d "$HOME/go/pkg/mod" ]; then
    echo "$HOME/go/pkg/mod"
  else
    echo "$CACHE_ROOT/mod"
  fi
}

# The compiler cache is safe for concurrent use; TCHESS_GOCACHE moves it, e.g. per worktree.
GOCACHE_DIR=${TCHESS_GOCACHE:-$CACHE_ROOT/build}
# HOME inside the container is a real, writable directory rather than /tmp: tests that render
# $HOME as ~ then see a realistic home, and tools that write dotfiles have somewhere to do it.
GOHOME_DIR=$CACHE_ROOT/home

# --- running a container --------------------------------------------------------------------

# Every build container is named and labelled after this tool, so none is left behind. --rm
# removes one when it exits; the trap removes the running one when this script is interrupted
# (ctrl+c, or an update being cancelled), before its client can; and each run first sweeps any
# stopped one that a hard kill (SIGKILL, a closed laptop) left. The images are kept: they are
# the shared build cache.
BUILD_LABEL=build.$BINARY=1
CONTAINER=
SEQ=0
# Per-run settings, changed only by the commands that need something else: cgo stays off
# except for the race detector, which cannot work without it; GOFLAGS pins -mod=readonly
# (a build may never change what it is building) except for tidy and lint.
CGO=0
RUN_GOFLAGS=-mod=readonly
TTY_FLAGS=

# Optional limits of the build container. Without them, a test that leaks or some builds at
# the same time (coding agents in worktrees) can take all the memory of the machine. The swap
# limit equals the memory limit, so a container that grows too large stops and does not swap.
# The Go runtime reads the processor limit and sets GOMAXPROCS from it, so benchmark numbers
# with and without a limit do not compare. Unset means no limit: an engine refuses a
# processor limit above the count of the machine, and some rootless setups refuse them all.
limit_flags() {
  if [ -n "${TCHESS_BUILD_MEMORY:-}" ]; then
    echo "--memory $TCHESS_BUILD_MEMORY --memory-swap $TCHESS_BUILD_MEMORY"
  fi
  if [ -n "${TCHESS_BUILD_CPUS:-}" ]; then
    echo "--cpus $TCHESS_BUILD_CPUS"
  fi
}

remove_container() {
  if [ -n "$CONTAINER" ]; then
    "$ENGINE" rm -f "$CONTAINER" >/dev/null 2>&1 || true
    CONTAINER=
  fi
}

sweep_containers() {
  # Word splitting is the point: one container ID per word.
  # shellcheck disable=SC2046
  set -- $("$ENGINE" ps -aq --filter "label=$BUILD_LABEL" --filter status=exited \
    --filter status=created 2>/dev/null || true)
  if [ $# -gt 0 ]; then
    "$ENGINE" rm -f "$@" >/dev/null 2>&1 || true
  fi
}

# worktree_mount prints the bind mount of the shared git directory when this tree is a linked
# worktree. Its .git is then a file that names a directory outside the tree. Without the mount,
# each git command inside the container fails with "not a git repository", also in a test that
# only asks a scratch repository. The directory goes to the same path in the container, so the
# gitdir line of the file resolves as it does on the host. A main tree or a clone has a .git
# directory and gets no extra mount.
worktree_mount() {
  [ -f .git ] || return 0
  common=$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null) || return 0
  case "$common" in
    *[:\ ]*) return 0 ;; # a colon or a space would split the -v argument
    /*) echo "-v $common:$common$1" ;;
  esac
}

# run executes "$@" (engine options, then the image and command) as the calling user.
run() {
  need_engine
  mod=$(modcache)
  mkdir -p "$mod" "$GOCACHE_DIR" "$GOHOME_DIR"
  z=$(engine_mount_suffix)
  gitmount=$(worktree_mount "$z")
  sweep_containers
  SEQ=$((SEQ + 1))
  CONTAINER=$BINARY-build-$$-$SEQ
  # A signal becomes exit 130 (128 + SIGINT) so callers see "interrupted", and the trap removes
  # the container first, which is what actually stops the build inside it.
  trap 'remove_container; exit 130' INT TERM HUP
  # No GOTOOLCHAIN override: a cached image older than the go line in go.mod then fetches that
  # exact toolchain into the module cache instead of failing; the version is still pinned.
  # $(engine_id_flags), $(limit_flags), $TTY_FLAGS and $gitmount are deliberately split into
  # separate words.
  # shellcheck disable=SC2046,SC2086
  set -- run --rm --name "$CONTAINER" --label "$BUILD_LABEL" \
    $(engine_id_flags) $(limit_flags) $TTY_FLAGS $gitmount \
    -e HOME=/gohome \
    -e CGO_ENABLED="$CGO" \
    -e GOFLAGS="$RUN_GOFLAGS" \
    -e GOCACHE=/gocache \
    -e GOMODCACHE=/gomodcache \
    -v "$PWD:/src$z" \
    -v "$GOCACHE_DIR:/gocache$z" \
    -v "$GOHOME_DIR:/gohome$z" \
    -v "$mod:/gomodcache$z" \
    -w /src \
    "$@"
  status=0
  if [ -n "$TTY_FLAGS" ]; then
    # Interactive: the terminal's own ctrl+c reaches the shell inside.
    "$ENGINE" "$@" || status=$?
  else
    # In the background and waited for, because sh defers a trap until a foreground child
    # returns: a signal would otherwise be acted on only after the whole build finished. `wait`
    # returns as soon as a trapped signal arrives, so the trap runs at once. Nothing here reads
    # stdin (a background job's stdin is /dev/null), which also keeps a piped installer safe.
    "$ENGINE" "$@" &
    wait $! || status=$?
  fi
  trap - INT TERM HUP
  remove_container
  return "$status"
}

# build_one cross-compiles for "os/arch" into $2.
#   CGO_ENABLED=0 (set by run): a static binary that runs on any glibc or musl host.
#   -trimpath: no host paths in the binary, so builds in different directories are identical.
#   -buildvcs=false: the version comes from the explicit stamp, never from whatever VCS data
#   the container can or cannot see (it has no git), which keeps the output reproducible.
build_one() {
  os=${1%/*}
  arch=${1#*/}
  out=$2
  run -e "GOOS=$os" -e "GOARCH=$arch" "$IMAGE" \
    go build -mod=readonly -trimpath -buildvcs=false -ldflags "$(ldflags)" -o "$out" .
}

# The tree's own Go files; caches and build output are not ours to format. .claude holds the
# worktrees of coding agents: each is a tree of its own, with its own build.sh.
GO_FILES='find . -name "*.go" -not -path "./.gocache/*" -not -path "./dist/*" -not -path "./vendor/*" -not -path "./.claude/*"'

# --- commands -------------------------------------------------------------------------------

cmd=${1:-build}
[ $# -gt 0 ] && shift

case "$cmd" in
  -h | --help | help)
    usage 0
    ;;
  build)
    target=$(host_target)
    build_one "$target" "./$BINARY"
    c=$(commit)
    echo "built ./$BINARY ($target, ${c:-dev})"
    ;;
  install)
    build_one "$(host_target)" "./$BINARY"
    # The fresh binary installs itself, so the knowledge of how to install travels with the
    # code. stdin is passed through: a terminal answers prompts, a pipe answers nothing.
    "./$BINARY" install -f "$@"
    ;;
  check)
    # The single quotes are deliberate: the script runs in the container's shell.
    # shellcheck disable=SC2016
    run "$IMAGE" sh -c '
      out=$(gofmt -l $('"$GO_FILES"'))
      if [ -n "$out" ]; then echo "gofmt needed (./build.sh fmt):"; echo "$out"; exit 1; fi
      go vet ./... && go test -count=1 ./...'
    CGO=1
    run "$RACE_IMAGE" go test -race -count=1 ./...
    echo "check passed"
    ;;
  test)
    [ $# -gt 0 ] || set -- ./...
    run "$IMAGE" go test "$@"
    ;;
  lint)
    # `go run pkg@version` resolves outside this module, so -mod=readonly must not apply.
    RUN_GOFLAGS=
    run "$IMAGE" go run \
      "github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$LINT_VERSION" \
      run --max-issues-per-linter 0 --max-same-issues 0 "$@" ./...
    ;;
  dist)
    rm -rf dist
    mkdir -p dist
    for p in $PLATFORMS; do
      echo "  $p"
      build_one "$p" "dist/$BINARY-${p%/*}-${p#*/}"
    done
    # COMMIT is what a release is: an install compares it with its own commit to learn whether
    # the release is newer. A dirty tree has no commit that names it, so it gets none, and a
    # dist without COMMIT cannot be installed as a release.
    if [ "$(dirty)" = true ] || [ -z "$(commit)" ]; then
      echo "  note: no dist/COMMIT (uncommitted changes, or no git history): do not publish this as a release" >&2
    else
      commit >dist/COMMIT
    fi
    # Bare names, so SHA256SUMS verifies wherever the files are copied. The tool is chosen
    # before anything runs: a failed first attempt would leave an empty SHA256SUMS behind for
    # the second one's glob to pick up. macOS has shasum, most Linux systems sha256sum.
    if command -v sha256sum >/dev/null 2>&1; then
      sum="sha256sum"
    else
      sum="shasum -a 256"
    fi
    # $sum is two words on macOS, deliberately split.
    # shellcheck disable=SC2086
    (cd dist && $sum -- * >SHA256SUMS)
    ls -l dist
    ;;
  fmt)
    # shellcheck disable=SC2016
    run "$IMAGE" sh -c 'gofmt -l -w $('"$GO_FILES"')'
    ;;
  tidy)
    RUN_GOFLAGS=
    run "$IMAGE" go mod tidy
    ;;
  go)
    run "$IMAGE" go "$@"
    ;;
  shell)
    # A shell with no terminal starts, reads nothing and hangs silently.
    if [ ! -t 0 ] || [ ! -t 1 ]; then
      echo "build.sh shell needs a terminal; run one command instead: ./build.sh go <args>" >&2
      exit 2
    fi
    TTY_FLAGS=-it
    run "$IMAGE" sh
    ;;
  clean)
    rm -f "./$BINARY"
    rm -rf dist
    if engine; then sweep_containers; fi
    echo "removed ./$BINARY and dist/; the shared caches stay in $CACHE_ROOT"
    ;;
  *)
    echo "unknown command: $cmd" >&2
    usage 2
    ;;
esac
