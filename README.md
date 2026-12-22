# tailchess

The game is tailchess, and its command is `tchess`. tailchess is chess for two people over a
Tailscale tailnet, played in the terminal. One player hosts, and the other player joins by
machine name. You can also play the computer, watch a game or run a tournament.

```sh
curl -fsSL https://github.com/hatspencer/tailchess/raw/main/install.sh | sh
```

```
tchess                 # the launcher: host, join, continue, settings and more
tchess host            # host a game
tchess join my-laptop  # join the game on the machine "my-laptop"
tchess solo            # play the computer
```

## Requirements

To play:

- Linux or macOS, amd64 or arm64.
- [Tailscale](https://tailscale.com/download) on the machine of each player, with the `tailscale`
  program. A game against the computer does not need it.

To install and to update:

- git.
- Docker or Podman, installed **and started**. On macOS, start Docker Desktop or run
  `podman machine start`.

The installer builds tchess from source in a container. You do not need Go or root. It installs
to `~/.tchess` and puts a link in `~/.local/bin`. If that directory is not on your `PATH`, the
installer prints the line to add.

<details>
<summary>Install a version, a fork or in another place</summary>

Put the variables after the pipe, on `sh`:

```sh
curl -fsSL https://github.com/hatspencer/tailchess/raw/main/install.sh | TCHESS_REF=<branch> sh
```

| variable | effect |
|---|---|
| `TCHESS_REF` | the branch, tag or commit to install |
| `TCHESS_COMMIT` | the full hash that you expect. The installer stops if it gets another commit |
| `TCHESS_REPO` | the repository of a fork or a mirror |
| `TCHESS_CONTAINER_ENGINE` | the container engines to try, in order (default `docker podman`) |
| `TCHESS_PREFIX`, `TCHESS_BIN_DIR` | the install directory and the directory of the link |

`sh -s -- --help` lists every option.

</details>

## Quick start

Check your machine first:

```sh
tchess doctor
```

### Host a game

1. Run `tchess host`, or choose "Host a game" in the launcher.
2. Send your friend the join command that tchess shows.
3. Wait for your friend. The game starts when both players are there.

Your machine runs the game. When you leave, the game ends for everybody. tchess saves it, and
you can continue it later.

### Join a game

1. Run `tchess ls` to see the games on your tailnet.
2. Run `tchess join <host>`, or choose the game under "Join a game" in the launcher.

If no seat is free, you watch the game. `tchess join <host> --watch` only watches.

### Play the computer

Run `tchess solo`. The computer has eight levels, and level 1 is the easiest. Set the level
with `tchess solo --level 5`, in the launcher, or with the `bot_level` setting.

## Features

- Shaded pieces on squares of wood, with animations. A small terminal gets chess symbols, and a
  terminal without colour gets letters.
- Keyboard, mouse or typed moves such as `Nf3`.
- Clocks from bullet to classical, a custom time, or no clock.
- Draw offers, requests to take a move back, and rematches.
- Up to 16 spectators for each game, and a chat for players and spectators.
- A computer opponent that needs no network.
- Tournaments: round robin, Swiss and knockout, with computer players if you want them.
- Saved games that you can continue, and PGN export.
- Highlights: the best moves of a game, played on the board or saved as a GIF.

## Game modes

A time is the minutes for each side, then the seconds that each move adds.

| mode | times |
|---|---|
| `bullet` | `1+0`, `2+1` |
| `blitz` | `3+2`, `3+0`, `5+0`, `5+3` |
| `rapid` (default) | `10+5`, `10+0`, `15+10` |
| `classical` | `30+0`, `30+20`, `60+30` |
| `untimed` | no clock |
| `custom` | 1 to 180 minutes, and 0 to 60 seconds |

```sh
tchess host --time 5+3      # the mode with this time, here blitz
```

`tchess guide modes` explains the clock, the draws and the levels of the computer.

## Tournaments

| format | players | how it works |
|---|---|---|
| `roundrobin` | 3 to 10 | everybody plays everybody |
| `swiss` | 4 to 16 | players with a similar score meet |
| `knockout` | 3 to 16 | the loser is out |

```sh
tchess host --format swiss --bots 2
```

The players join as they join a single game, and wait in the lobby. The host presses `s` to start.
`tchess guide tournaments` explains the rounds, the score and the tiebreaks.

## Save and continue

The host saves a game after every move, and a tournament too. To continue:

```sh
tchess games                    # the saved games and their IDs
tchess host --resume <id>       # hosts an unfinished game again
tchess solo --resume <id>       # continues a game against the computer
tchess games export <id>        # prints a game as PGN
tchess highlights play <id>     # plays the best moves on the board
tchess highlights export <id>   # saves them as a GIF
```

The other player joins again and gets the same seat. The clocks stand still until both players are
back. `tchess guide saved` tells where the files are.

## Keys

| keys | what they do |
|---|---|
| arrows, `h` `j` `k` `l` | move the cursor |
| `enter`, `space` | pick up a piece, and drop it |
| mouse | click or drag a piece to its square |
| `e4`, `Nf3`, `O-O` | type a move, then press `enter` |
| `esc` | put the piece back, or clear the typed move |
| `d`, then `enter` | offer a draw, accept the offer, or claim a draw |
| `u` | ask to take the last move back |
| `y`, `x` | accept or decline what your opponent asks |
| `R` | resign. It asks first |
| `n` | ask for a rematch, when the game is over |
| `f` | turn the board round |
| `[`, `]` | step back and forward through the moves |
| `\` | go back to the live position |
| `c` | copy the game as PGN |
| `tab` | write in the chat |
| `?` | show the help |
| `q` | leave. It asks first while you play |

`tchess keys` prints this list and the keys of the tournament lobby.

## Commands

| command | what it does |
|---|---|
| `tchess`, `tchess play` | opens the launcher |
| `tchess host` | hosts a game or a tournament, and plays in it |
| `tchess join <host>` | joins a game by machine name or address |
| `tchess serve` | hosts without a game screen |
| `tchess ls` | lists the games on your tailnet |
| `tchess solo` | plays the computer |
| `tchess games` | lists the saved games. `games export` prints one as PGN, and `games delete` removes one |
| `tchess highlights <id>` | lists the best moves of a saved game. `highlights play` shows them on the board, and `highlights export` saves them as a GIF |
| `tchess keys` | prints the keys |
| `tchess frame` | prints one still frame of a screen, with example data |
| `tchess setup` | asks for the most important settings |
| `tchess config` | shows or changes the settings |
| `tchess guide` | shows the manual |
| `tchess doctor` | checks Tailscale, the game port and this machine |
| `tchess completion` | prints or installs completion for bash, zsh or fish |
| `tchess prompt` | prints a segment for your shell prompt when an update waits |
| `tchess version` | shows the build, and if a newer one exists |
| `tchess update` | installs the latest build |
| `tchess install` | installs this build |
| `tchess uninstall` | uninstalls tchess; `tchess purge` is the same command |
| `tchess schema` | prints the JSON Schema of the `--json` output of a command |

`tchess help <command>` shows the flags of a command. `config`, `doctor`, `games`,
`highlights`, `keys`, `ls` and `version` accept `--json`. `--no-anim` turns the animations off for one run.

## Settings

Change a setting in the launcher or with `tchess config set <key> <value>`.

| key | default | values |
|---|---|---|
| `name` | your Tailscale or system user | your name, up to 24 characters |
| `mode` | `rapid` | a mode from [Game modes](#game-modes) |
| `time` | `10+5` | minutes, `+`, seconds |
| `color` | `random` | `white`, `black`, `random` |
| `bot_level` | `3` | `1` to `8` |
| `format` | `single` | `single`, `roundrobin`, `knockout`, `swiss` |
| `rounds` | `0` | rounds of a Swiss tournament, `0` to `15`. `0` is automatic |
| `bots` | `0` | computer players in a tournament, `0` to `15` |
| `port` | `6464` | `1024` to `65535` |
| `autosave` | `on` | `on`, `off` |
| `board_theme` | `classic` | `classic`, `green`, `blue`, `midnight`, `mono` |
| `pieces` | `auto` | `auto`, `pixel`, `glyph`, `letter` |
| `blocks` | `quadrant` | `quadrant`, `octant`, `half` |
| `sound` | `on` | `on`, `off` |
| `splash` | `on` | `on`, `off` |
| `theme` | follows the terminal | a colour theme. The shell completion lists them |
| `animations` | `on` | `on`, `off` |
| `fps` | `auto` | `auto`, `30`, `20`, `15` |
| `autoupdate` | `on` | `on`, `off` |
| `branch` | the branch of the install | the branch that updates follow |

The config file is `~/.config/tchess/config`. A variable such as `TCHESS_MODE` overrides the
file, and a flag overrides the variable. `tchess guide configuration` tells more.

## Update and uninstall

tchess installs updates in the background. `tchess config set autoupdate off` turns that off.

```sh
tchess update                 # the latest build
tchess update -b <branch>     # a branch, which later updates follow
tchess update -c <commit>     # one commit, which stays until -f or -b
tchess update -f              # back to the default branch
tchess uninstall              # uninstall. It asks about the settings and the saved games
tchess uninstall --all        # uninstall, and remove the settings and the saved games
```

If `tchess` does not start, the installer can remove it:

```sh
curl -fsSL https://github.com/hatspencer/tailchess/raw/main/install.sh | sh -s -- --uninstall
```

## Troubleshooting

Run `tchess doctor` on both machines. It tells what is wrong and how to correct it.

- **Nobody can join.** Run `tailscale up` on the host. Without Tailscale, only the host machine
  can join.
- **The join command gets no answer.** The game uses TCP port 6464. Allow that port in the access
  rules of your tailnet and in the firewall of the host.
- **The port is in use.** Host on another port with `tchess host --port 7000`. The other
  player then joins with `tchess join <host>:7000`.
- **`tchess ls` does not show the game.** The search looks at one port. Use
  `tchess ls --port N` with the port of the host.
- **The board looks wrong.** Make the terminal larger, or run
  `tchess config set pieces letter`.
- **The build fails.** Make sure that Docker or Podman runs.

The game listens on the tailnet address of the host and on `127.0.0.1`. Other networks cannot
reach it.

## Build from source

`./build.sh` runs the Go toolchain in a container:

```sh
git clone https://github.com/hatspencer/tailchess.git
cd tchess
./build.sh install    # builds and installs this checkout
./build.sh build      # builds ./tchess for this machine
./build.sh check      # gofmt, vet and the tests
./build.sh help       # the other commands
```

`playtest/run.sh` records the screens as PNG and GIF files with
[VHS](https://github.com/charmbracelet/vhs). `playtest/run.sh --help` tells you what it needs.

[CLAUDE.md](CLAUDE.md) describes the code and its rules for a contributor or a coding agent.
