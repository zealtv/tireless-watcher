# Changelog

## v0.2.0 (2026-11-29)

Install, remove and run on Linux; place cards on any side; jump keys; and a glance you can check.

- `tireless-watcher uninstall [--dry-run]` removes the host sessions, key tables and state files the
  map made, and nothing that only looks like them. It reports only what it removed, and it prints what
  only you can remove (the binding, the hooks). The printed hook commands are guarded, so an agent
  harness keeps working after the binary goes.
- `--version` and a full `--help`. The map needs tmux 3.2 or newer and says so at launch, and draws
  with at least 256 colours inside tmux.
- Runs on Linux (tested on Linux Mint 22.3 with tmux 3.4).
- The README walks through Install, First run, The binding, What it creates and Remove.
- Place a card on any side of another: `tireless-watcher place <window> --right-of|--left-of|--above|--below
  <origin> [--step …]`, or `@tw-place` set to `below:@1` and the like.
- Jump keys: `b` goes back to the previous selection, `a` to the next window needing attention, and
  `u` to the selected window's parent.
- A trackpad swipe keeps the axis of its first event until the wheel goes quiet for 200 ms, so a
  sideways pan doesn't pick up vertical strays.
- `tireless-watcher glance-check [-t pane]` shows how the map reads and draws a glance file. A stale
  glance file shows its age, dimmed, at the end of its box's head row.
- `scripts/glance-run` keeps the window's name, removes its glance file when the command ends, and shows
  a command-line row only when the command has arguments.
- `skills/glance` covers an agent's own pane, box-width limits, and `glance-check`.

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
