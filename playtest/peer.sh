#!/bin/sh
# The other player of a tape: tchess in a second, hidden terminal, which answers on its turn.
#
#   peer.sh "<tchess command>" <ply>:<move> ...
#
# The peer types <move> when the game on this machine has <ply> half-moves. `tchess ls` tells
# the ply, so the peer needs no fixed times. For a join, the peer first waits for a game that
# is open, and then for 4 s, so that a tape can take a picture of the host that waits.
# The peer plays as Grace, in a home of its own. It stops when the shell of the tape stops.
set -eu

command=$1
shift

# The peer is a player on a different machine: it must not share the saved games of the tape.
home=$(mktemp -d)
keys=$home/keys
mkfifo "$keys"
trap 'kill $(jobs -p) 2>/dev/null || true; rm -rf "$home"' EXIT
trap 'exit 0' INT TERM HUP
export TCHESS_NAME=Grace TCHESS_DATA_DIR="$home/data" TCHESS_CONFIG_DIR="$home/config"

at_ply() { tchess ls --json 2>/dev/null | grep -Eq "\"ply\": *$1(,|\$)"; }

case "$command" in
  join*)
    until at_ply 0; do sleep 0.3; done
    sleep 4
    ;;
esac

script -qec "stty rows 30 cols 100; exec tchess $command" /dev/null <"$keys" >/dev/null 2>&1 &
exec 3>"$keys"
for answer in "$@"; do
  until at_ply "${answer%%:*}"; do sleep 0.3; done
  sleep 1
  printf '%s\r' "${answer#*:}" >&3
done
wait
