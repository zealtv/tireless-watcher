# Changelog

## v0.1.0 (2026-11-28)

First release. An overview map of the windows in a tmux session, for watching many agents at once:
each window is a card on a canvas you can pan and zoom, showing its panes and their state in more
detail the closer you zoom. A double-click enters the window in tmux; the map never resizes your windows.

- Card states from `tireless-watcher hook` and tmux options, with sleep, notes, meters and glance.
- A sidebar with the window tree, a command palette, a filter, and a key table (`?`).
- A resizable sidebar: drag its divider (16 to 60 columns); the width is saved with the layout.
- `v` toggles the live near view, real pane screens in the near boxes.
- `@tw-idle`: a program's own idle line ("next: fix-flake +2") on its pane and card while nothing else
  speaks.
- A glance from any program without tmux calls: write one file per pane
  (`tireless-watcher glance-path`, [docs/glance-file.md](docs/glance-file.md)), or wrap a command with
  `scripts/glance-run`.
- `skills/glance`: a skill for an agent writing a glance for a program it doesn't own.
- A window stays working while its agent's background jobs run: Claude Code's Stop hook no longer reads
  as done while a background command is still going.
- See [docs/reference.md](docs/reference.md) for the full behaviour.
