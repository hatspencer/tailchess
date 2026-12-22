# Playing over the tailnet

One player hosts the game. The other players join the machine of the host. No other server
takes part.

## Before you start

- Tailscale runs on each machine: `tailscale up`.
- The machines are in the same tailnet, or one user shares the host machine with the other.
- The access rules of the tailnet allow TCP port 6464 to the host.

## Host a game

```bash
tchess host
```

In the launcher, choose "Host a game" and then "Start hosting". The host screen also sets the
format, the mode, the time, your colour, the opponent and the port. Press `y` there to copy the
join command.

A host listens on two addresses: the tailnet IPv4 address of the machine, and `127.0.0.1`. Other
networks cannot reach the game. When Tailscale does not run, only your own machine can join.

Your machine runs the game. When you leave, the game ends for everybody. tchess saves it, and
you can continue it later.

## Host without playing

```bash
tchess serve
```

`tchess serve` hosts a game and opens no game screen. It prints one line for each event. Two
other people take the seats. The first player who joins gets the side of the `color` setting. In a
tournament, that player presses `s` to start.

Press `ctrl+c` to stop the host. `tchess serve --resume <id>` continues the game.

## Join a game

```bash
tchess ls                    # the games on your tailnet
tchess join my-laptop        # the machine that hosts
tchess join my-laptop:7000   # another port
tchess join 100.64.0.7       # an address
tchess join my-laptop --watch
```

In the launcher, "Join a game" lists the games on your tailnet. Press `enter` to join one, or
`a` to type an address. Press `r` to look again.

`tchess ls` asks each online machine of your tailnet for a game. It shows the host, the
players, the mode, the state and the ping.

## Watch a game

A game has two seats and room for 16 spectators. When no seat is free, you join as a spectator.
To watch and leave the seat free, use `--watch`, or press `s` on the game in the launcher.

Spectators see the board and the clocks, and they can write in the chat. To let friends watch you
play the computer, host with `tchess host --bot`.

## Chat

Press `tab`, type your message and press `enter`. A message has up to 200 characters. The players
and the spectators see it.

## When the connection breaks

tchess connects again by itself and tries for about one minute. The host keeps your seat, but
your clock continues to run. After that minute, run the same join command again. On the same machine,
tchess remembers your seat. On another machine, use the same name.

## Problems

| What you see | What to do |
|:--|:--|
| Only this machine can join | Run `tailscale up` on the host |
| The port is in use | Run `tchess ls`. If no game uses the port, host with `--port N` |
| `tchess ls` does not show the game | Run `tchess ls --port N` with the port of the host |
| The join command gets no answer | Allow TCP port 6464 in the tailnet rules and in the firewall of the host |

`tchess doctor` checks Tailscale, the port and the directory for saved games. Run it on both
machines.
