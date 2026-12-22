# Configuration

tchess needs no configuration, because each setting has a default. `tchess setup` asks for
the settings that matter most. The launcher changes settings too, and saves each change at once.

## The game

| Key | Default | What it sets |
|:--|:--|:--|
| `name` | empty | Your name, up to 24 characters. When it is empty, tchess uses your Tailscale or system user |
| `mode` | `rapid` | The mode of a new game: `bullet`, `blitz`, `rapid`, `classical`, `untimed` or `custom` |
| `time` | `10+5` | The minutes for each side, then the seconds that each move adds |
| `color` | `random` | The side of the host, and your side against the computer: `white`, `black` or `random` |
| `bot_level` | `3` | The strength of the computer, `1` to `8` |
| `format` | `single` | What you host: `single`, `roundrobin`, `knockout` or `swiss` |
| `rounds` | `0` | The rounds of a Swiss tournament, up to 15. `0` lets the number of players decide |
| `bots` | `0` | The computer players in a tournament that you host, up to 15 |
| `port` | `6464` | The port of a host, and the port that the search for games uses |
| `autosave` | `on` | Saves a hosted game after every move |

The topic "Game modes and clocks" lists the times of each mode.

> [!NOTE]
> The search for games looks at one port. Players who change `port` must choose the same port.

## The look

| Key | Default | What it sets |
|:--|:--|:--|
| `board_theme` | `classic` | The colours of the board: `classic`, `green`, `blue`, `midnight` or `mono` |
| `pieces` | `auto` | The pieces: `pixel`, `glyph`, `letter`, or `auto` for what fits the terminal |
| `blocks` | `quadrant` | The characters that the board is drawn with: `quadrant`, `octant` or `half` |
| `theme` | empty | The colours of all other text. When it is empty, tchess follows your terminal |
| `animations` | `on` | The splash, the moving pieces, the captures and the spinners |
| `fps` | `auto` | The most frames each second while pieces move: `30`, `20`, `15` or `auto` |
| `splash` | `on` | The splash at start-up |
| `sound` | `on` | The terminal bell when the opponent moves |

With `auto`, the size of the terminal sets the first frame rate. The rate goes down while frames are
slow. A fixed rate of `15` sends less data over a slow SSH connection.

Each character cell of the board shows two colours, and `blocks` sets which shapes divide the cell:

- `quadrant` divides a cell in four. Nearly each terminal and font has these characters.
- `octant` divides a cell in eight, so that the pieces have the smoothest edges. The characters are
  from Unicode 16. If the pieces have holes, boxes or question marks, your font does not have them.
  An exported recording always uses `quadrant`, because VHS does not have them.
- `half` divides a cell in two. Use it when the quadrants do not fit together in your font.

A terminal with true colour shows the pieces with light, shadow and smooth edges, on squares of wood.
A terminal with 256 or 16 colours shows them in flat colours.

## Updates

| Key | Default | What it sets |
|:--|:--|:--|
| `autoupdate` | `on` | Installs updates in the background. `off` only reports them |
| `branch` | empty | The branch that updates follow. When it is empty, updates follow the branch of the install |

## Changing a setting

```bash
tchess config                    # every setting, its value and its source
tchess config set mode blitz
tchess config set time 3+2
tchess config get mode
tchess config unset mode         # back to the default
tchess config edit               # opens your editor on the file
tchess config path               # prints the location of the file
```

## Where a value comes from

tchess uses the first of these sources that sets a value:

1. a command-line flag, for example `--mode` or `--level`
2. the environment variable `TCHESS_<KEY>`, for example `TCHESS_BOARD_THEME=blue`
3. the config file
4. the default

The config file is `~/.config/tchess/config`. It has one `key=value` on each line. It follows
`$XDG_CONFIG_HOME` on Linux and on macOS. `TCHESS_CONFIG_DIR` moves the directory.

> [!NOTE]
> A bad line does not stop tchess. The next source in the list supplies the value.
> `tchess config` and `tchess doctor` report the line.

## Environment variables

| Variable | Effect |
|:--|:--|
| `NO_COLOR=1` | Plain text everywhere. The board shows letters |
| `TCHESS_FORCE_COLOR=1` | Colour also in a pipe, for `tchess help \| less -R` |
| `TCHESS_NO_ANIM=1` | Still frames, no animations. The flag `--no-anim` does the same |
| `TCHESS_LISTEN` | The addresses of a host, as `host` or `host:port` with commas between them |
| `TCHESS_TAILSCALE` | The path of the `tailscale` program |
| `TCHESS_DATA_DIR` | The directory that contains the saved games |
