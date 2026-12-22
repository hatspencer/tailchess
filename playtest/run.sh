#!/bin/sh
# Record the screens of tchess with VHS: PNG screenshots and GIFs in playtest/out.
#
#   playtest/run.sh                    record every tape in playtest/tapes
#   playtest/run.sh solo small         record these tapes
#   playtest/run.sh --no-build solo    record with the ./tchess that is there
#   playtest/run.sh --list             list the tapes
#   playtest/run.sh --help             this text
#
# A tape is a script for VHS (https://github.com/charmbracelet/vhs). VHS types the keys of the
# tape into a hidden terminal and takes pictures of it. A tape is not a test: examine the pictures.
#
# The script builds ./tchess with ./build.sh build. Then it uses `vhs` from the PATH, version 2
# or later. If that is absent, it runs the pinned VHS image with Docker or Podman. It installs
# nothing. The first run in a container downloads the image (approximately 1.5 GB).
#
# A tape runs with a scratch home in a temporary directory, which the script removes. The home,
# the settings and the saved games of the developer do not change. The container has no network.
#
# Environment:
#   TCHESS_CONTAINER_ENGINE  engines to try, in order (default: "docker podman")
#   TCHESS_VHS_IMAGE         the VHS image (default: ghcr.io/charmbracelet/vhs:v2.0.1)
#   TCHESS_VHS_ROUTE         "local" or "container": use only this route
set -eu

ROOT=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
TAPES=$ROOT/playtest/tapes
OUT=$ROOT/playtest/out
# A fixed version: the commands of a tape and the font change between releases of VHS.
IMAGE=${TCHESS_VHS_IMAGE:-ghcr.io/charmbracelet/vhs:v2.0.1}

fail() {
  echo "error: $1" >&2
  shift
  for line in "$@"; do echo "  $line" >&2; done
  exit 1
}

usage() {
  awk 'NR == 1 { next } /^#/ { sub(/^# ?/, ""); print; next } { exit }' "$0"
}

list() {
  for f in "$TAPES"/*.tape; do
    if [ -e "$f" ]; then basename "$f" .tape; fi
  done
}

build=yes
while [ $# -gt 0 ]; do
  case "$1" in
    -h | --help) usage; exit 0 ;;
    --list) list; exit 0 ;;
    --no-build) build=no; shift ;;
    -*) echo "error: unknown option $1; see playtest/run.sh --help" >&2; exit 2 ;;
    *) break ;;
  esac
done

# shellcheck disable=SC2046
[ $# -gt 0 ] || set -- $(list)
for name in "$@"; do
  [ -f "$TAPES/$name.tape" ] || fail "no tape named $name." "Tapes: $(list | tr '\n' ' ')"
done

# --- the route ------------------------------------------------------------------------------

# The tapes use Set Columns and Set Rows, which came with VHS 2.
local_vhs() {
  command -v vhs >/dev/null 2>&1 || return 1
  case "$(vhs --version 2>/dev/null)" in
    *" v"[01].* | *" "[01].*) return 1 ;;
  esac
}

ENGINE=
find_engine() {
  for candidate in ${TCHESS_CONTAINER_ENGINE:-docker podman}; do
    command -v "$candidate" >/dev/null 2>&1 || continue
    "$candidate" info >/dev/null 2>&1 || continue
    ENGINE=$candidate
    return 0
  done
  return 1
}

route=${TCHESS_VHS_ROUTE:-}
case "$route" in
  local) local_vhs || fail "vhs 2 or later is not on the PATH." "See https://github.com/charmbracelet/vhs" ;;
  container) find_engine || fail "no container engine answers." "Start Docker or Podman." ;;
  '')
    if local_vhs; then
      route=local
    elif find_engine; then
      route=container
    else
      fail "vhs 2 or later is not on the PATH, and no container engine answers." \
        "Install VHS (https://github.com/charmbracelet/vhs), or start Docker or Podman." \
        "Tried the engines: ${TCHESS_CONTAINER_ENGINE:-docker podman}"
    fi
    ;;
  *) fail "TCHESS_VHS_ROUTE is \"local\" or \"container\", not \"$route\"." ;;
esac

# --- the binary -----------------------------------------------------------------------------

# The container is Linux. On macOS it needs the Linux binary, which only `dist` builds.
binary=$ROOT/tchess
target=build
if [ "$route" = container ] && [ "$(uname -s)" != Linux ]; then
  case "$(uname -m)" in
    x86_64 | amd64) arch=amd64 ;;
    *) arch=arm64 ;;
  esac
  binary=$ROOT/dist/tchess-linux-$arch
  target=dist
fi
if [ "$build" = yes ]; then "$ROOT/build.sh" "$target"; fi
[ -x "$binary" ] || fail "$binary is absent." "Run ./build.sh $target first."

# --- recording ------------------------------------------------------------------------------

WORK=$(mktemp -d "${TMPDIR:-/tmp}/tchess-playtest.XXXXXX")
CONTAINER=
cleanup() {
  if [ -n "$CONTAINER" ]; then "$ENGINE" rm -f "$CONTAINER" >/dev/null 2>&1 || true; fi
  rm -rf "$WORK"
}
trap cleanup EXIT
trap 'exit 130' INT TERM HUP
mkdir -p "$OUT" "$WORK/bin"
cp "$binary" "$WORK/bin/tchess"
cp "$ROOT/playtest/peer.sh" "$WORK/bin/peer.sh"

# tape_env prints the environment of a tape, one word for each variable; $1 is the scratch
# directory as the tape sees it. No path here has a space, except perhaps a strange TMPDIR.
tape_env() {
  echo "HOME=$1/home XDG_CONFIG_HOME=$1/home/.config XDG_CACHE_HOME=$1/home/.cache" \
    "XDG_DATA_HOME=$1/home/.local/share XDG_STATE_HOME=$1/home/.local/state" \
    "TCHESS_CONFIG_DIR=$1/home/config TCHESS_CACHE_DIR=$1/home/cache" \
    "TCHESS_DATA_DIR=$1/home/data TCHESS_STATE_DIR=$1/home/state" \
    "TCHESS_NAME=Ada TCHESS_AUTOUPDATE=off TCHESS_LISTEN=127.0.0.1:6464" \
    "COLORTERM=truecolor LANG=C.UTF-8"
}

# record runs VHS on one tape, with playtest/out as its directory. Each tape gets a new home. The
# old pictures of the tape go first, so that a tape that fails leaves no picture of another run.
record() {
  rm -rf "$WORK/home" "$OUT/$1.gif" "$OUT/$1"-*.png
  mkdir -p "$WORK/home"
  echo "==> $1"
  if [ "$route" = local ]; then
    # env -i: no TCHESS_ variable of the developer reaches the tape.
    # shellcheck disable=SC2046
    (cd "$OUT" && env -i $(tape_env "$WORK") PATH="$WORK/bin:$PATH" TERM="${TERM:-xterm-256color}" \
      vhs "$TAPES/$1.tape")
    return
  fi
  # As in build.sh: the files must belong to this user, and SELinux needs a label.
  z=
  idflags="--user $(id -u):$(id -g)"
  if [ "$ENGINE" = podman ]; then
    z=,z
    if [ "$(podman info --format '{{.Host.Security.Rootless}}' 2>/dev/null)" = true ]; then
      idflags=--userns=keep-id
    fi
  else
    case "$("$ENGINE" info --format '{{.SecurityOptions}}' 2>/dev/null)" in
      *selinux*) z=,z ;;
    esac
  fi
  envflags=
  for v in $(tape_env /playtest); do envflags="$envflags -e $v"; done
  CONTAINER=tchess-playtest-$$
  # $idflags and $envflags are deliberately split into words.
  # shellcheck disable=SC2086
  "$ENGINE" run --rm --name "$CONTAINER" --hostname box --network none $idflags $envflags \
    -e PATH=/playtest/bin:/usr/local/bin:/usr/bin:/bin \
    -v "$WORK:/playtest:rw$z" -v "$TAPES:/tapes:ro$z" -v "$OUT:/out:rw$z" \
    -w /out "$IMAGE" "/tapes/$1.tape"
  CONTAINER=
}

# VHS fails when the text that a tape waits for does not appear. The other tapes still run.
failed=
for name in "$@"; do record "$name" || failed="$failed $name"; done
[ -z "$failed" ] || fail "these tapes did not finish:$failed" "The log above shows the last screen of each."
echo "The pictures are in $OUT"
