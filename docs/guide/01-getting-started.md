# Getting started

**tchess** is chess for two people over a Tailscale tailnet. You play it in the terminal.
You can also play the computer, watch a game or play a tournament.

## Install

```bash
curl -fsSL https://github.com/hatspencer/tailchess/raw/main/install.sh | sh
```

The installer builds tchess from source in a container. It needs git, and Docker or Podman.
The container engine must run.

Then check your machine:

```bash
tchess doctor
```

> [!TIP]
> `tchess doctor` tells you what is wrong and how to correct it. Run it first when you
> have a problem.

## Your first game

To play the computer, you need no network:

```bash
tchess solo
```

To play a friend, both of you need tchess and Tailscale:

1. Run `tchess host` on your machine.
2. Send your friend the join command that tchess shows.
3. Your friend runs that command, for example `tchess join my-laptop`.

The game starts when both players are there. The topic "Playing over the tailnet" tells you more.

## The launcher

`tchess` without a command opens the launcher. The arrow keys move, `enter` chooses and `esc`
goes back. `?` shows all the keys.

| Item | What it does |
|:--|:--|
| Host a game | Hosts a game or a tournament with the settings that you choose |
| Join a game | Lists the games on your tailnet, or takes an address |
| Continue a game | Hosts an unfinished game again. The launcher shows it only when there is one |
| Play the computer | Starts a game against the computer |
| Settings | Changes your name, the board and the other settings |
| Keys | Shows the keys of the game |
| Saved games | Opens a finished game, move by move, or plays its best moves |
| Changelog | Shows the latest changes, and which of them you have |
| Doctor | Checks Tailscale, the game port and this machine |
| Help & links | Opens the manual, the source or the issues page in your browser |
| Update | Shows an update that waits, and installs it |
| Uninstall | Removes tchess. It asks first |

## Making a move

Use one of these ways:

- Move the cursor with the arrow keys. Press `enter` to pick up a piece, and `enter` to drop it.
- Click a piece and then its square, or drag the piece.
- Type the move, for example `e4`, `Nf3` or `O-O`. Then press `enter`.

## The keys of a game

| Keys | What they do |
|:--|:--|
| `↑` `↓` `←` `→`, `h` `j` `k` `l` | Move the cursor |
| `enter`, `space` | Pick up a piece, and drop it |
| `esc` | Put the piece back, or clear the typed move |
| `d`, then `enter` | Offer a draw, accept the offer, or claim a draw |
| `u` | Ask to take the last move back |
| `y`, `x` | Accept or decline what your opponent asks |
| `R` | Resign. It asks first |
| `n` | Ask for a rematch, when the game is over |
| `f` | Turn the board round |
| `[`, `]` | Step back and forward through the moves |
| `\` | Go back to the live position |
| `c` | Copy the game as PGN |
| `tab` | Write in the chat. `enter` sends and `esc` leaves |
| `?` | Show the help |
| `q` | Leave. It asks first while you play |

`tchess keys` prints the keys of the game and of the tournament lobby.

## Reading this guide

- `tchess guide --list` numbers the topics.
- `tchess guide 2` or `tchess guide config` opens one topic. A prefix or a word is enough.
- `tchess guide --raw` prints the Markdown source.

A long page opens in your pager. Set `NO_PAGER=1` to print it directly.
