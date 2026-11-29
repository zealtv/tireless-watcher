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
   After the first write, run `tireless-watcher glance-check -t "$pane"` once to see how the map reads
   it (section 7).
4. **On every way out** (normal end, Ctrl-C, hangup, kill, the watched program exiting) remove the file.
   Use a `trap ... EXIT` plus `HUP INT TERM` traps that `exit`. A file left behind keeps showing until
   its pane closes, and hides what the pane really runs.

`scripts/glance-run` is a working template of this loop for any command (`scripts/glance-run make test`).
It `exec`s the command, so the window keeps the command's name (`htop`, not `sh`) and no trap survives
to remove the file. A background loop does that instead: each second it checks the command's PID
(`kill -0 $$` still names it after the `exec`), removes the file once it is gone, and ignores HUP and
INT so a signal to the whole process group cannot stop it first. Use the traps above when you don't `exec`.

## 4. Limits

- The map reads the first 16 KiB. The badge line keeps 8 entries of 16 cells; the list keeps 16 rows
  of 60 cells; longer text is cut with `…`, extra rows show as `+N`.
- Boxes are small: at far zooms only the badge line shows. Put what matters there.
- No expiry by age: an unchanging glance stays. A dead pane draws nothing. Once the file is 5 minutes
  old the box's head row ends with its age, dim (`12m`, `2h`), so a stale glance shows it is stale.
- The map never writes, moves or deletes your file, and never resizes a window to fit it.
- **Box width.** A pane's box is often only about 30 cells wide, and the head column takes the
  longest head in the list (docs/glance.md). Keep heads to 6 cells or fewer, rows under 25, and badge
  entries under 16. A row longer than that wraps or loses its middle.
- **Say only what no other pane shows.** Usage, another agent's own state, and a loom's stitches each
  have a pane of their own. A row that repeats them takes the room your own state needs.

## 5. An agent's own pane

An agent (Claude Code, Codex) can give the pane it runs in a glance, so the map shows where its work
stands. Agent CLIs set no `@tw-glance-*` options as of 2026-11-28, so the file is what shows. There is
no wrapper and no trap: the agent writes the file itself at each event (it starts, a step begins, a
result comes in) with a one-shot writer, and never on a timer.

- **Badge line:** a short label for the work, the state with its mark and role, and the clock time
  that state began, as an unlabelled entry (`:13:52`). The file is static, so a clock time stays true
  where a duration would go stale. Put the step here, not in a row. The map adds the file's age once
  it is 5 minutes old (section 4), so the clock time is optional: it says when the state began, the
  age when the file last changed.
- **Line 2:** the model, as a plain label (`:Opus 5.5`), with no head and no state colour.
- **Rows:** only facts that could change, such as the latest result and any failure. Write no rows
  for zero or "none yet". Make the words agree with the colour.
- **One meaning per colour:** `busy` ◐ working now, `hold` ‖ stalled until a named party acts
  (`‖ check slot`, `‖ Bob`), `ok` ● passed or ready, `bad` failed, plain or `quiet` for facts.
- **Write it first thing**, re-derive the path on each write, and at the agent's final stop write a
  final state (`ok:● ready`) rather than removing it, so the box shows the result. Whoever ends the
  work removes it.
- A glance never sets the card's state. A hook does that. Give a stop to wait a short note, a word
  or two naming the party (`tireless-watcher hook wait 'Bob'`, `hook wait 'check slot'`), and keep the
  detail in the glance. The note is what keeps the wait: the Stop hook's bare `done` at the turn's end
  leaves only a wait, done or fail that carries a note, so a bare `hook wait` reads done by the time
  anyone looks (`docs/reference.md`, Harness hooks).
- **Which events:** a new step, a stop to wait (on a party or a check slot), a result that changes a
  row, and the final stop. Not every command: about one write per step is enough.
- **Two pieces of work in one pane:** when the label changes part way, keep the finished one as a row
  (`ok:uninstall › 3 commits`).
- **Keep the badge short.** A far card keeps the badge line alone and drops entries from its end, so a
  long label loses the state (an 11-cell `orchestrate` left only the label; `run` kept `‖ workers`), and
  a 30-cell box drops the clock first. Labels of about 8 cells, one-word steps, and the clock only when
  it helps.
- **Write it in one guarded command**, so a failed `glance-path` writes nothing (unguarded, an empty `$f`
  left a stray `.tmp` in a worktree). `glance-path` needs `$TMUX`: never `unset TMUX` in the shell that
  writes the glance; put commands that need it unset in a subshell, `( unset TMUX; … )`.

  ```sh
  glance() { f=$(tireless-watcher glance-path) && printf '%s\n' "$@" >"$f.tmp" && mv -f "$f.tmp" "$f"; }
  glance ":uninstall;busy:◐ tests;:14:40" ":Opus 5.5" "ok:vet › pass"
  ```
- A final stop with nothing to report is just the badge and model line: `:readme;ok:● ready`, `:Sonnet 5.5`.
- **Check it yourself.** An agent in a pane can't open the map to look, so after its first write, and
  after any change to its layout, it runs `tireless-watcher glance-check` (its own pane by default) and
  reads the parse, the "ignored or changed" list and the 30-cell box (section 7).

```text
:place-below;hold:‖ check slot;:13:49
:Opus 5.5
ok:pinned › pass
ok:mutants › 9/9 caught
quiet:3 commits
```

## 6. Worked example: htop from `ps`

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

## 7. Check that it shows

1. Run `tireless-watcher glance-check` (this pane) or `tireless-watcher glance-check -t "$pane"`. It
   uses the map's own parser and renderer and changes nothing. It prints:
   - the file's path, when it was written and whether the box shows its age yet;
   - each badge and each row as parsed: its role, its mark (its own or the role's), its text, or its
     head and body, with their cells;
   - **ignored or changed**: anything the map drops or reads differently from what you may have meant,
     and why: an unknown role (`bbusy`) or a missing colon (drawn plain), an entry with no text, a blank
     line, a `;` that splits a row in two, text cut to 16 or 60 cells, badges past 8 and rows past 16;
   - the map's drawing of the pane as a box 30 cells wide, and as a far card (the badge line alone).

   It exits non-zero when there is no file, the file holds no entry, or the map ignores the file (older
   than the tmux server). Fix what it lists, write again, and run it again.
2. It does not read the options, which win over the file. Make sure none is set:
   `tmux show -p -t "$pane" -v @tw-glance-far; tmux show -w -t "$pane" -v @tw-glance-far` (and `-s`,
   `-g`, and the same for `@tw-glance-mid`) print nothing.
3. If you can see the map (`tireless-watcher`), zoom in on the window until the pane's box shows rows
   (75% or so) and read it; zoom out to about 33% and the card's line for the pane reads the badge line.
4. Stop the program or the sidecar and check the file is gone (`ls "$f"` fails) and the box shows the
   command again.
