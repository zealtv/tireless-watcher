# A glance from any program: write one file

*Written 2026-11-28 (`glance-for-any-program`, on a branch for Bob to try), from his ask: "super simple…
maybe a file the agent can write to… simplicity and flexibility are the key".*

This page is everything an agent needs to give a program, any program (a build script, nano, htop),
a glance on tireless-watcher's map without making a single tmux call. It covers the file. What the
entries mean, and how the map draws them, is [glance.md](glance.md), sections 3 and 4; the file holds
exactly what the two options hold.

## 1. The path

One file per pane. Ask the map's own binary for it, from inside tmux:

```sh
f=$(tireless-watcher glance-path)              # this pane ($TMUX_PANE)
f=$(tireless-watcher glance-path -t %12)       # another pane: an agent writing for htop
```

It prints the path the map reads for that pane and makes its directory. To see how the map reads what
you wrote there, `tireless-watcher glance-check [-t pane]` prints each entry as parsed, what is ignored
and why, and the map's drawing of the pane's box and far card (read-only; it makes no directory). So the writer and the map
agree on the state directory, and no one parses `$TMUX`. It exits 1 outside tmux; write nothing then.
The path is the map's state directory + `glance/<server PID>/<pane ID>`, for example
`~/.local/state/tireless-watcher/glance/23778/%12`. tmux never gives two panes of one server the same
ID, so the path names one pane for the life of its server. A file older than the server's start is
ignored, so one left by an earlier server whose PID was reused never shows.

**An agent in a sandbox** needs write access to that directory
(`${XDG_STATE_HOME:-~/.local/state}/tireless-watcher/glance/`). A sandbox that allows writes only in its
working tree or its own temporary directory can't publish a glance; add the directory to what it may
write.

Without the binary (a script on a machine that only has tmux), the same path in `sh`, using the same
`$XDG_STATE_HOME` as the map:

```sh path
t=${TMUX%,*}
dir="${XDG_STATE_HOME:-$HOME/.local/state}/tireless-watcher/glance/${t##*,}"
mkdir -p "$dir"
f="$dir/$TMUX_PANE"
```

## 2. The format

Plain UTF-8 text:

- **line 1** is the badge line, exactly what `@tw-glance-far` holds: `role:text` entries joined by `;`;
- **every later line** is the list, what `@tw-glance-mid` holds: one entry a line (or several joined
  by `;`). Blank lines are skipped. An empty first line means no badge line.

```text
:htop;busy:◐ 3;bad:✗ 1
busy:◐ make -j8 › 92% cpu
busy:◐ node › 1.2 GB
bad:✗ zombie 4411
```

draws `htop ◐3 ✗1` heading the pane's box, with the three rows under it, and `htop ◐3 ✗1` as the
pane's line on a far card. The roles are `ok busy hold bad other quiet` and the empty role; marks,
the ` › ` head and body and every limit are as [glance.md](glance.md) gives them for the options.

## 3. Writing it

Write the whole file at once, through a temporary name and a rename, so the map never reads half:

```sh
printf '%s\n' ':build;busy:◐ 3m' 'quiet:make test' >"$f.tmp" && mv -f "$f.tmp" "$f"
```

Write it when something changes. The map looks once a second, so writing more often shows nothing new.
**Remove it** (`rm -f "$f"`) when the program ends, on every way out you control, and once at start in
case an earlier run died. A file left behind keeps showing until its pane closes, and a glance replaces
the pane's command and directory lines, so a forgotten file hides what the pane runs.

## 4. What the map does with it

- It reads the file on the tick it already runs (one `list-panes` a second): one directory listing for
  the server, and a file is read again only when its size or modification time changed. A file named
  for no pane of the session is never opened.
- It reads at most the first **16 KiB**; each part then keeps the options' limits (8 badges of 16
  cells, 16 list rows of 60 cells, `+N` for the rest).
- Control characters become spaces, as tmux makes them in an option; `\r\n` line ends are fine.
- **The options win.** A pane that has `@tw-glance-far` or `@tw-glance-mid` by any scope (its own, its
  window's, its session's or a global value) draws the options, and its file is ignored.
- A dead pane draws nothing. There is no expiry by age: an unchanging glance (nano editing one file) is
  still true. Delete the file to take the glance away.
- **It shows the file's age** once the file is 5 minutes old, from its modification time and the map's
  clock: the box's head row ends with it, dim, after the badges (`htop ◐3 12m`; then `2h`, `3d`),
  and badges drop from the end to make its room. A far card's line does not show it. So a glance that
  stopped changing says so; rewriting the file (even with the same text) makes it fresh again. There is no
  protocol change: a writer that puts a clock time in its badge line may keep it, but need not.
- It never writes, moves or deletes your file.

## 5. A worked example: wrap the program

`scripts/glance-run` gives any command a glance without changing it, and leaves its terminal alone, so
it works for interactive programs too:

```sh
scripts/glance-run make test     # box: "make ◐2m", the command line, "since 14:02"
scripts/glance-run htop          # box: "htop ◐2m", "since 14:02" (no arguments, no command-line row)
```

It writes the file from section 1 (by the `sh` fallback, so it runs without the binary on `$PATH`),
then replaces itself with the command (`exec`), so the command keeps its PID and tmux names the
window after it (`htop`, not `sh`). Because nothing of the script is left to run a trap, a small
background loop does the clean-up: each second it checks that the command's PID still exists and
removes the file when it does not, so the file goes within about a second of the command ending by a
normal exit, Ctrl-C, a hangup or a kill. The loop ignores HUP and INT, so a signal sent to the whole
process group still leaves it to clean up. Every fifth second it refreshes the time taken, writing
only when the text changes. Read it as the template
for a richer one: a wrapper for htop could read `ps` each few seconds and write the busiest processes as
list rows; one for nano could write the file it edits and whether it is saved.
