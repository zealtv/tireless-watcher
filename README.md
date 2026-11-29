# tireless-watcher

An overview map of your tmux windows, for watching many agents at once.

Each window is a card on a canvas you can pan and zoom. Zoom in and a card shows its panes and
what state they are in: working, waiting for you, done, failed, asleep. Double-click a card to
go into that window. The map never resizes your windows.

![The map: eight windows as cards, with the sidebar open](docs/screenshot.png)

## Install

You need [Go](https://go.dev) (1.27.4, or any Go from 1.21, which fetches it) and
[tmux](https://github.com/tmux/tmux) 3.2 or newer. No tmux configuration is needed: the map works
with stock settings.

```sh
git clone https://github.com/zealtv/tireless-watcher.git
cd tireless-watcher
make install        # installs to ~/.local/bin; put that on your PATH
tireless-watcher --version
```

`make install PREFIX=/some/dir` installs to `/some/dir/bin` instead.

## First run

Run `tireless-watcher` in a terminal.

- Inside tmux it opens the map for your current session.
- In a plain terminal it lists your tmux sessions, plus **+ New session**, and opens the map in the one
  you choose. With no tmux server running, it starts a session and opens the map in it.

A small help panel covers the map the first time. Any key closes it and does nothing else. Then click
a card or press an arrow key to select one, and `Enter` or a double-click goes into that window.
Running `tireless-watcher` again, or the binding below, brings you back to the map. To quit the
map, press `>`, `q`, `Enter`.

## The binding

To open the map with a tmux key, add the line `tireless-watcher --print-binding` prints to your tmux
config, and reload it:

```sh
tireless-watcher --print-binding >> ~/.tmux.conf     # bind m run-shell -b 'tireless-watcher'
tmux source-file ~/.tmux.conf
```

Then press prefix and `m`.

- **It replaces tmux's own `prefix m`**, which marks the pane (`select-pane -m`). Use another key by
  editing the line.
- **tmux must be able to find `tireless-watcher`.** The key runs with the `PATH` your tmux server
  started with. If it shows `'tireless-watcher' returned 127`, put the full path in the line
  (`bind m run-shell -b '/home/you/.local/bin/tireless-watcher'`), or restart tmux from a shell that
  has it on its `PATH`.

## What it creates

- While a map runs, one tmux session named `tw-map-` and 24 hex digits, holding one window, with a
  key table of the same name. Quitting the map removes both.
- A state directory, `~/.local/state/tireless-watcher` (`$XDG_STATE_HOME/tireless-watcher` if you set
  it): lock files, and `layouts/`, where it keeps where your cards sit.
- Nothing else. It edits no config file, changes no tmux setting of yours, and leaves your windows,
  their sizes and their options alone.

## Remove

Quit the map, then:

```sh
tireless-watcher uninstall --dry-run     # lists what it would remove, and removes nothing
tireless-watcher uninstall
```

It removes the map sessions and key tables it left behind and the files it wrote in the state directory
(then the directory, if nothing else is in it), and refuses while a map runs. Anything else it finds
there it keeps and names. It changes no config, so it prints what is left for you: the binary (`rm` its path), the
binding line (to put tmux's `prefix m` back on a running server: `tmux bind m select-pane -m`), and any
agent hooks.

## Keys

The mouse does everything too: click to select, double-click to enter, drag to pan, scroll to zoom.

| Key | Action |
|---|---|
| arrows, `h` `j` `k` `l` | select the nearest card |
| `Enter` | go into the selected window |
| `+` `-` `0` | zoom in, zoom out, 100% |
| `b` / `a` / `u` | back to the window selected before / the next window needing attention / the selected window's parent |
| `f` / `Space` | fit all cards / fill the view with the selected one |
| `/` | filter cards by name |
| `s` | show or hide the sidebar |
| `>` | command palette: every action, by name |
| `?` | the full key list |
| `>` `q` `Enter` | quit the map (the palette's Quit) |

## For programs and agents

A program can tell the map its state, a note or a small view of itself with
`tireless-watcher hook` and a few tmux options. The details are in [docs/](docs/):

- [docs/reference.md](docs/reference.md): everything the map does, and its options and commands
- [docs/interface.md](docs/interface.md): the tmux options a program can set
- [docs/glance.md](docs/glance.md): how a program draws a small view of itself on its card

`scripts/demo-server.sh` stages the demo server the screenshot comes from.
