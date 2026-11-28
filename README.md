# tireless-watcher

An overview map of your tmux windows, for watching many agents at once.

Each window is a card on a canvas you can pan and zoom. Zoom in and a card shows its panes and
what state they are in: working, waiting for you, done, failed, asleep. Double-click a card to
go into that window. The map never resizes your windows.

![The map: eight windows as cards, with the sidebar open](docs/screenshot.png)

## Install

You need [Go](https://go.dev) and [tmux](https://github.com/tmux/tmux).

```sh
git clone https://github.com/zealtv/tireless-watcher.git
cd tireless-watcher
make install        # installs to ~/.local/bin; put that on your PATH
```

## Open it

Run `tireless-watcher` in a terminal. Inside tmux it opens the map for your current session;
outside tmux it lets you choose a session or start a new one.

To open it with a tmux key, add the line that `tireless-watcher --print-binding` prints to
your tmux config (it is `bind m run-shell -b 'tireless-watcher'`), then press prefix and `m`.

## Keys

The mouse does everything too: click to select, double-click to enter, drag to pan, scroll to zoom.

| Key | Action |
|---|---|
| arrows, `h` `j` `k` `l` | select the nearest card |
| `Enter` | go into the selected window |
| `+` `-` `0` | zoom in, zoom out, 100% |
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
