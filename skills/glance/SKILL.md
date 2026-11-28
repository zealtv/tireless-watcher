---
name: glance
description: Write a custom glance for a program you don't own (htop, nano, a build, a REPL) so its tmux pane shows a short live summary on tireless-watcher's map, by writing one plain-text file per pane, with no tmux calls and no change to the program. Use when asked to give a pane, program or wrapper a glance, to show a program's state on the tireless-watcher map, or to make a pane say more than its command line there.
---

# Write a glance for any program

tireless-watcher draws each tmux window as a card and each pane as a box. A **glance** is the short
summary a pane's box shows in place of its command and directory: one badge line (`htop ◐3 ✗1`) and
up to 16 list rows under it. Any process can publish one by writing a file. This skill is the loop; the
contract is in two docs, which win where they differ from this page:

- [docs/glance-file.md](../../docs/glance-file.md): the file, its path, how the map reads it.
- [docs/glance.md](../../docs/glance.md): what the entries mean (roles, marks, head and body) and how
  each zoom draws them.

## When to use it

- A pane runs a program that publishes nothing (htop, nano, `make`, a test watcher), and someone wants
  its box to say what matters: progress, counts, the busiest process, the file being edited.
- You can run a wrapper around the program, or a sidecar loop beside it. The program itself stays
  unchanged and keeps its terminal.

Not for programs that already set the `@tw-glance-far` / `@tw-glance-mid` tmux options: **the options
win** over the file at any scope (pane, window, session or global), and the file is then ignored.

## 1. Find the path

```sh
f=$(tireless-watcher glance-path) || exit 0        # this pane ($TMUX_PANE); exits 1 outside tmux
f=$(tireless-watcher glance-path -t %12) || exit 0 # another pane, e.g. the one running htop
```

It prints the file the map reads for that pane and makes its directory. Find another pane's ID with
`tmux list-panes -a -F '#{pane_id} #{pane_current_command}'`. Without the binary, glance-file.md
section 1 gives the same path in `sh`. A sandboxed agent needs write access to that directory.

## 2. The format

UTF-8 text. **Line 1** is the badge line: `role:text` entries joined by `;`. **Each later line** is one
list row, `role:text`. The roles are `ok busy hold bad other quiet`, or empty (`:htop`, a plain label).

```text
:htop;busy:◐ 3;bad:✗ 1
busy:◐ make › 92% cpu
quiet:node › 1.2 GB
```

Always write the colon. `;` separates entries, so replace it in your own text. ` › ` splits a row into
head and body. A label first, then counts, most important first.

## 3. Write, refresh, clean up

1. **On start**, remove any file an earlier run left: `rm -f "$f"`.
2. **Write the whole file at once**, through a temporary name and a rename, so the map never reads half:
   `printf '%s\n' "$text" >"$f.tmp" && mv -f "$f.tmp" "$f"`.
3. **Write only when the text changes.** The map looks once a second; faster shows nothing new.
4. **On every way out** (normal end, Ctrl-C, hangup, kill, the watched program exiting) remove the file.
   Use a `trap ... EXIT` plus `HUP INT TERM` traps that `exit`. A file left behind keeps showing until
   its pane closes, and hides what the pane really runs.

`scripts/glance-run` is a working template of this loop for any command (`scripts/glance-run make test`).

## 4. Limits

- The map reads the first 16 KiB. The badge line keeps 8 entries of 16 cells; the list keeps 16 rows
  of 60 cells; longer text is cut with `…`, extra rows show as `+N`.
- Boxes are small: at far zooms only the badge line shows. Put what matters there.
- No expiry by age: an unchanging glance stays. A dead pane draws nothing.
- The map never writes, moves or deletes your file, and never resizes a window to fit it.

## 5. Worked example: htop from `ps`

htop runs in pane `%12`. A sidecar (in any pane, or backgrounded) shows the three busiest processes:

```sh
#!/bin/sh
pane=%12
f=$(tireless-watcher glance-path -t "$pane") || exit 0
rm -f "$f"
trap 'rm -f "$f" "$f.tmp"' EXIT
trap 'exit 129' HUP; trap 'exit 130' INT; trap 'exit 143' TERM
last=
while tmux display -p -t "$pane" '#{pane_current_command}' 2>/dev/null | grep -qx htop; do
	rows=$(ps -A -o pcpu=,comm= | sort -rn | head -3 |
		awk '{ n = $0; sub(/^ *[0-9.]+ +/, "", n); sub(".*/", "", n); gsub(";", ",", n)
		       printf "%s:%s › %s%% cpu\n", ($1 >= 50 ? "busy" : "quiet"), n, $1 }')
	hot=$(printf '%s\n' "$rows" | grep -c '^busy:')
	text=$(printf ':htop;busy:◐ %s\n%s' "$hot" "$rows")
	[ "$text" = "$last" ] || { printf '%s\n' "$text" >"$f.tmp" && mv -f "$f.tmp" "$f"; last=$text; }
	sleep 2
done
```

It stops, and the trap removes the file, once the pane no longer runs htop. The one tmux call here only
watches the pane; publishing needs none.

## 6. Check that it shows

1. `cat "$f"`: line 1 is the badge line, every later line a row, each with its colon.
2. Make sure no option overrides it:
   `tmux show -p -t "$pane" -v @tw-glance-far; tmux show -w -t "$pane" -v @tw-glance-far` (and `-s`,
   `-g`, and the same for `@tw-glance-mid`) print nothing.
3. Open the map (`tireless-watcher`), zoom in on the window until the pane's box shows rows (75% or so),
   and read the badge line and rows. Zoom out to about 33%: the card's line for the pane should read the
   badge line.
4. Stop the program or the sidecar and check the file is gone (`ls "$f"` fails) and the box shows the
   command again.
