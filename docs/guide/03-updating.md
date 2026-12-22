# Updating

tchess can update itself. When `autoupdate` is `on`, it looks for a newer build in the
background and installs it. The next start uses the new build.

An update builds tchess from source. It needs git, and Docker or Podman.

## Update by hand

```bash
tchess version     # shows the build, and if a newer one exists
tchess update      # gets and installs the latest build
```

In the launcher, press `u` when a newer build waits.

## Choose what to follow

```bash
tchess update -b <branch>          # installs a branch, and follows it
tchess update -c <commit>          # installs one commit, and stays on it
tchess update -f                   # goes back to the default branch
tchess config set autoupdate off   # reports updates only
tchess version --offline           # does not use the network
```

> [!WARNING]
> An update replaces the installed program. Keep your own changes in a checkout, not in the
> installed copy.

## Uninstall

```bash
tchess uninstall
```

`tchess uninstall` removes the program, its link and the completion lines in your shell files. It
asks first. It then asks if it must also remove your configuration and your saved games.
`tchess uninstall --all` removes everything. `tchess purge` is the same command.

The launcher has an "Uninstall" item with the same two choices.

---

The source is at <https://github.com/hatspencer/tailchess>. Report a problem on its issues page.
