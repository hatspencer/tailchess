# Saved games

The host saves a game after every move. Only the machine of the host has the saved game. The
`autosave` setting turns this off.

## Continue a game

```bash
tchess games                    # the saved games and their IDs
tchess host --resume <id>       # hosts an unfinished game again
tchess solo --resume <id>       # continues a game against the computer
```

The start of an ID is enough. When you leave an unfinished game, tchess prints the
command that continues it.

In the launcher, choose "Continue a game". The other player then joins with the usual join
command, and gets the same seat. On another machine, that player must use the same name.

The clocks continue from the saved time. They stand still until both players are back.

## Continue a tournament

A saved tournament continues in the same way. The players join again. A game
that was in progress waits up to two minutes for its players. Then its clock runs.

## Look at a finished game

In the launcher, choose "Saved games" and then a game. `[` and `]` step through the moves.

## Export a game

```bash
tchess games export <id>              # prints the PGN
tchess games export <id> > game.pgn   # writes it to a file
```

For a tournament, `tchess games export` prints each finished game.

PGN is the usual text format for chess games. Other chess programs can open it.

## Highlights

tchess can find the best moves of a saved game: sacrifices, mates, tactics and comebacks. The
search takes about two seconds.

```bash
tchess highlights <id>          # the list
tchess highlights play <id>     # the moves on the board, one after the other
tchess highlights export <id>   # the same as a GIF
```

In the launcher, press `h` on a game in "Saved games" or "Continue a game".

| Key | While the reel plays |
|:--|:--|
| `space` | Pauses and continues |
| `←` `→` | Goes to another move |
| `q` | Leaves |

`--top 3` takes three moves, and the maximum is 20. `--speed slow` or `--speed fast` changes the
speed. `--loop` plays the reel again until you leave.

### Save the highlights as a GIF

```bash
tchess highlights export <id> --out best.gif
tchess highlights export <id> --out best.mp4 --board-theme green
```

The name of the file ends in `.gif`, `.mp4` or `.webm`. Without `--out`, tchess writes
`tchess-<id>-highlights.gif` in the current directory. It replaces an existing file only with
`--yes`. `--cols` and `--rows` change the size of the picture.

[VHS](https://github.com/charmbracelet/vhs) makes the recording. VHS is a separate program that
records a terminal. tchess finds it in one of two ways:

- `vhs` is on your `PATH`.
- On Linux, `podman` or `docker` is installed. tchess then runs the container image of VHS.

> [!NOTE]
> The first export in a container downloads the image, about 1.45 GB. Later exports use it again.

A recording takes longer than the reel plays. A reel of five moves plays for about 40 seconds.

## Delete a game

```bash
tchess games delete <id>
```

In the launcher, press `x` on a game in "Saved games" or "Continue a game". Both ways ask first.
When you delete a tournament, its finished games stay.

## Where the files are

The saved games are in `~/.local/share/tchess/games`. They follow `$XDG_DATA_HOME`, and
`TCHESS_DATA_DIR` moves the data directory. An unfinished game is a `.json` file. A finished
game also has a `.pgn` file.

> [!WARNING]
> A `.json` file contains the keys to the seats of its players. Do not share it. Share the PGN.
