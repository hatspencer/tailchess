# Game modes and clocks

The host chooses the mode and the time of a game. A time has the form `minutes+seconds`. In
`10+5`, each side starts with 10 minutes, and each move adds 5 seconds.

| Mode | Times |
|:--|:--|
| `bullet` | `1+0`, `2+1` |
| `blitz` | `3+2`, `3+0`, `5+0`, `5+3` |
| `rapid` | `10+5`, `10+0`, `15+10` |
| `classical` | `30+0`, `30+20`, `60+30` |
| `untimed` | No clock |
| `custom` | 1 to 180 minutes, and 0 to 60 seconds |

The first time of a mode is its default. If the `time` setting is not a time of the mode, the
game uses the default of the mode.

```bash
tchess host --mode blitz        # the default time of the mode, or the time setting
tchess host --time 5+3          # the mode that has this time
tchess host --time 25+10        # no mode has this time, so the mode is custom
```

## The clock

The clock of White starts when both players are in the game. A player whose time ends loses. If
the opponent has too few pieces to give mate, the game is a draw.

A player who leaves keeps the seat, and the clock of that player continues to run.

## Draws

- A player can offer a draw. The opponent accepts or declines it.
- A player can claim a draw when a position occurs three times.
- A player can claim a draw after 50 moves without a capture or a pawn move.
- The game ends by itself after five repetitions, or after 75 such moves.

`d` and then `enter` does the offer, the acceptance and the claim.

## Taking a move back

`u` asks to take the last move back. A human opponent must accept. The computer always accepts.

## After the game

`n` asks for a rematch. When both players agree, a new game starts with the colours changed. `c`
copies the game as PGN.

## The computer

```bash
tchess solo
tchess solo --level 5 --color white
```

The computer has eight levels. The flag `--level` or the `bot_level` setting chooses the level.

| Level | Strength |
|:--|:--|
| 1 | beginner |
| 2 | novice |
| 3 | casual player |
| 4 | regular player |
| 5 | keen player |
| 6 | club player |
| 7 | good club player |
| 8 | strong club player |

The mode, the time and your colour come from the same settings as for a hosted game.
