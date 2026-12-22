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
