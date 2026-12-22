# Tournaments

A host can run a tournament on one machine and one port. All the players join that machine. The
games of a round run at the same time.

## The formats

| Format | Players | How it works |
|:--|:--|:--|
| `roundrobin` | 3 to 10 | Everybody plays everybody |
| `swiss` | 4 to 16 | Players with a similar score meet. No pair meets twice |
| `knockout` | 3 to 16 | The loser is out |

The computer players count as players.

## Start a tournament

```bash
tchess host --format swiss --rounds 5
tchess host --format knockout --bots 4
```

1. Host the tournament with a command above, or set the format on the host screen.
2. Send the players the join command. They join as they join a single game.
3. Wait in the lobby until all the players are there.
4. Press `s` to start.

A person who joins after the start is a spectator.

`rounds` is for `swiss` only. With `0`, the number of players decides the rounds.

## The lobby

The lobby shows the players, the standings and the games of each round. It has its own chat.

| Keys | What they do |
|:--|:--|
| `s` | Start the tournament, as its host |
| `r` | Say that you are ready for the next round |
| `↑` `↓`, `enter` | Pick a game, and watch it |
| `esc` | Go from a game back to the lobby |
| `[`, `]` | Look at another round |
| `tab` | Write to everybody in the lobby |
| `q` | Leave the tournament |

## The rounds

tchess opens your game when the round starts. It takes you back to the lobby when the game is
over. You can then watch the other games.

The next round starts 20 seconds after the last game of the round. It starts at once when all the
human players press `r`.

A tournament always has a clock. If the mode is `untimed`, the games are rapid `10+5`. The clock
of an absent player runs, and that player loses on time. A tournament game has no rematch, and a
player cannot take a move back.

## The score

A win gives 1 point and a draw gives ½ point. A bye gives 1 point. Tiebreaks decide between
players with the same score:

- Round robin: Sonneborn–Berger, then the result between these players.
- Swiss: Buchholz, then Sonneborn–Berger.

In a knockout, a drawn game has a replay at blitz `3+2` with the colours changed. If the replay
is a draw too, the player with Black in the replay goes on. When a round has a free place, the
players who joined first get the byes.

## Stop and continue

The host saves the tournament as it saves a game. The topic "Saved games" tells how to continue
it.
