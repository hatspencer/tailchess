# tchess: notes for a coding agent

`tchess` is a terminal chess game for a Tailscale tailnet, written in Go. It uses Bubble Tea v2
and Lip Gloss v2 (`charm.land/...`). This file tells you how to change the tool and keep the
contracts that its tests pin.

## Build and test

Go is possibly not on the host. `./build.sh` runs the toolchain in a pinned container.

```sh
./build.sh check                      # gofmt, vet, tests, then tests with -race: run before committing
./build.sh test ./internal/config/... # some tests, with go test arguments
./build.sh build                      # ./tchess for this machine
```

These commands update the golden files: `./build.sh test . -run TestHelpGolden -update` and
`./build.sh test . -run TestSchemaGolden -update-schema`. Update a golden file only when you
intend to change the help or a JSON document. Read the diff.

## Layout

| Path | What lives there |
|:--|:--|
| `main.go` | blank imports of every command package; a command without an import does not exist |
| `cmd/<name>/` | one command each; `cmd/keys` is a small complete command to copy |
| `internal/cli/` | the dispatcher: global flags, routing, `--json` and confirmation guards, signals |
| `internal/app/` | `Context` (what a command gets), identity, the layout decision, errors |
| `internal/config/` | the one key table (`Keys`) and its resolution |
| `internal/doctor/` | the checks of `tchess doctor` |
| `internal/kit/` | reusable packages (ui, shell, registry, secrets, install, ...); tool-neutral |
| `docs/guide/` | the manual, compiled into the binary (`tchess guide`); one Markdown file for each topic |
| `playtest/` | the VHS tapes and the script that records them; see "Seeing the screens (VHS)" |

Keep `internal/kit` free of all that is specific to this tool. It reads the name and the
environment-variable prefix of the tool through `internal/kit/tool`, never from a literal.

## The layout

`internal/app/layout_choice.go` holds the layout decision (`app.Layout`): the surface (`home`,
`dashboard`, `view` or `none`), whether the tool has the shell, the command that a bare
`tchess` opens at a terminal, the wordmark style, the animation (`on` or `off` as the default
of the `animations` setting, or `none`; and the parts that move), and who decided. The code reads it, and
`layout_test.go` compares it with the command table. Change the decision there, then make the
code agree.

The surface of this tool is `view`, and the tool has no shell. A bare `tchess` opens the
launcher through `cmd/play`. The screen of the launcher is in `internal/tui/menu`. The screen of
the game is in `internal/tui/game`.

A full-screen frame is exactly the terminal at each size. Each thing that a full-screen view
shows is also the output of a plain command, for pipes and scripts.

## Adding a command

1. Create `cmd/<name>/<name>.go` with an `init` that calls `cli.Register(cli.Command{...})`.
2. Add `_ "tailchess/cmd/<name>"` to `main.go`.
3. Add the name to `commands` in `registry_test.go`. If the command changes something, add
   the name to `writers` also.
4. If the command sets `JSON: true`, add a command line for it to `jsonRuns`
   (`json_contract_test.go`). Then update the schema golden file.
5. Update the help golden file and run `./build.sh check`.

Declare what the command is. The dispatcher enforces the declaration, and thus no command can
omit a rule:

- `Pos` and `Flags`: the help, completion (bash, zsh and fish) and the schema all
  come from them. `Pos[i].Values` completes position i. `Directory` completes paths.
- `Subcommands`: `tchess completion install` routes to a registered, Hidden `completion-install`.
- `Writes`: at a terminal, the dispatcher asks before the command runs. Without a terminal or
  with `--json`, the dispatcher refuses the command unless the command line has `--yes`.
- `JSON` + `Result`: `--json` emits one JSON document (`ctx.EmitJSON`). Without `JSON`,
  `--json` is a usage error, never prose.
- `Interactive`: the command reads the keyboard.
- `Lean`: the command runs where speed is critical (a prompt segment). It makes no terminal
  query and prints nothing on an error.

## Rules a command keeps

- Return an exit code. Never call `os.Exit`. The exit codes are 0 ok, 1 failure, 2 usage,
  130 interrupted.
- Print prose through `ctx.Out` (stderr with `--json`), JSON documents through
  `ctx.EmitJSON`, and errors through `ctx.Fail(app.Errorf(code, exit, ...).WithHint(...))`.
- Write to `ctx.Stdout`/`ctx.Stderr`, never to `os.Stdout`. For live output, use
  `ui.StartProgressTo(ctx.Stdout, ...)` and `ui.Reveal(ctx.Stdout, ...)`.
- Ask through `ctx.Prompt()` (an `app.Asker`). It is a raw-mode reader at a terminal, and lines
  from stdin in a test.
- Pass `ctx.Ctx` to each call that blocks. The first Ctrl-C cancels it.
- Examine `ctx.Terminal` before an operation that needs a user.

## Settings

A setting is one entry in `config.Keys`. Its environment variable (`TCHESS_<KEY>`),
validation, `config show` and completion all come from that entry. Read the setting with
`ctx.Cfg.Get/Bool/Int`.

`tchess` has no secret. No key in `config.Keys` has `Secret: true`, and no command stores a
secret. The support for secrets in `internal/config` and `internal/kit/secrets` comes from the kit.

## Output and terminals

- Colour comes from `ui` styles (`ui.StyleBold`, `ui.StyleDim`, ...). These styles are
  already off when stdout is not a terminal or `NO_COLOR` is set. Do not build Lip Gloss
  colours manually.
- Only the `ui.InitColor` call of the dispatcher can query the terminal. Do not add queries.
- The default theme follows the colours of the terminal. A full theme (`midnight`) paints
  the background, and the user selects it with the `theme` setting. It paints with OSC 11 on
  stderr, only when stdout and stderr are terminals.
- A new palette colour that must look correct on a 16-colour terminal names its index
  (`ui.AdaptiveColor{..., ANSI: "3"}`). `TestSixteenColourPicks` pins the base palette.
- A Bubble Tea program gets `tea.WithColorProfile(ui.ProgramProfile())`. It carries a full
  theme in its View: `ui.ThemeColors()` into `BackgroundColor`/`ForegroundColor`, with
  `ui.SetViewPaints(true)` while it runs. `tui.Session.Run` does both.
- A Bubble Tea program writes nothing to the terminal behind the renderer. For the clipboard,
  use `tea.SetClipboard` and `ui.RunClipboardTool` off the update loop.
- Do not set `WindowTitle`, `ProgressBar` or `ProgramStatus` by default. The title becomes
  blank on exit, and the others go to the terminal without a capability check.
- Animations are decoration. With animations off (pipe, CI, `TCHESS_NO_ANIM=1`), the output
  must give the same information.

## Tests

- The tests of the root package run the real command table in-process (`runTool` in
  `helpers_test.go`), with a scratch home and no network. Use `tool.Env("X")`, not a literal
  `TCHESS_X`.
- `layout_test.go` holds the tool to its layout decision. The tests of a screen are in its
  package (`internal/tui/menu/menu_test.go`, `internal/tui/game/game_test.go`).
- `dist_test.go` pins the build scripts against the code. Its failure message tells you what
  changed.
- `release_test.go` pins release binaries: `Releases` in `internal/app/identity.go` and
  `RELEASES_DEFAULT` in `install.sh` have the same address (the two are empty for a tool that
  is built from source), and `install.sh` runs only a download whose checksum agrees.

## Seeing the screens (VHS)

[VHS](https://github.com/charmbracelet/vhs) types the keys of a tape into a hidden terminal and
takes pictures. Use it when you change a screen, its colours or an animation.

```sh
playtest/run.sh             # build, then record each tape
playtest/run.sh solo small  # some tapes
playtest/run.sh --list      # the names of the tapes
```

- Read the PNG files in `playtest/out/`. The comment at the top of a tape says what each file shows.
- A tape is not a test. `./build.sh check` never needs VHS, and no test compares a picture.
- The script uses `vhs` from the PATH, or a pinned container image. It installs nothing.
- A tape runs in a scratch home. Use only invented names and data in a tape.
- Add a tape in `playtest/tapes/` for a new screen. Set the window with `Set Columns` and `Set Rows`.
- Wait for text on the screen with `Wait+Screen /text/`. Do not guess the time with `Sleep`.
- Put `Sleep 200ms` after each `Screenshot`. Without it, the picture can show the next key.
- `playtest/peer.sh` is the second player of a network game in a tape.

## Do not

- Import `github.com/charmbracelet/bubbletea`, `github.com/charmbracelet/lipgloss` or
  `github.com/muesli/termenv` (v1). Use the `charm.land/.../v2` modules.
- Edit `go.sum` manually, or add a dependency when the standard library does the same work.
- Write to the real home, keyring or network of the developer from a test.

## Writing rules (STE-Dev)

These rules apply to new documents, decision records, commit messages, pull requests, tickets and comments, and to each sentence that you change in them. They do not apply to user interface text, marketing text or quotations. Do not change other text unless a person asks for a rewrite. A rewrite keeps each fact.

- An instruction has a maximum of 20 words. A descriptive sentence has a maximum of 25 words.
- If a sentence is too long, divide it. Do not remove articles or facts to make it shorter.
- Write one instruction in each sentence. Two or more steps are a numbered list.
- Use one name for one thing.
- Use the active voice and name who acts: "The server validates the token."
- Give each fact one home. Other text links to that home.
- Commit: the subject is one imperative sentence of a maximum of 72 characters. Add a description only if the subject cannot hold the reason. The description is a list of short sentences.
- Decision record: the title states the decision.
- Report: tell what you checked and what you did not check. Separate what you saw from what you think.

These rules are sufficient. If you have the skill `ste-dev`, it gives more advice, templates and a checker.

## Commits

Commits and pull requests carry no attribution lines: no `Co-Authored-By`, no
`Claude-Session`, no "Generated with" footer and no session link.
