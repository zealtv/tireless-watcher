# The interface between programs and the map

This file is the one place that says how a program in a tmux window reaches
tireless-watcher's card for that window, and what the map does to Bob's windows in
return. It was written on 2026-11-26 (`one-voice-per-window`), from the code as it
stood then; `internal/canvas/interface_test.go` holds the parts a test can hold.

## The rules

- **Optional both ways.** A program that sets these options runs the same with no
  map, no tmux or an older map: every option is a plain tmux user option, and a
  program guards on `$TMUX` and `$TMUX_PANE` and does nothing outside tmux. The map
  draws a full card for a window with none of them.
- **The map only reads.** It reads every option below in one `list-panes` call a
  second (`@tw-focus` in the capture header while a live box is drawn), so a reading
  costs no extra tmux process. It never sets or clears a program's option. Clearing a
  report belongs to the program that made it.
- **Tolerant, versionless.** An option that does not parse is ignored and the card
  draws as it would without it. No option carries a version; a later map may read
  more than this one does, and an earlier one ignores what it does not know.
- **Text is cut where it is drawn.** The map keeps up to the "limit" below and cuts to
  the room a card has at that zoom. Prose (a note, status text, a headline) cuts at its end with `…`;
  a name (a window or stitch name in a title bar, the sidebar or the palette, a glance list row) cuts in the
  middle, keeping its start and its end (`glance-…1-plain`; the origin-trimmed name of a worker card too).
  Before cutting, a box with empty rows below its last line wraps onto them: a pane's note, status text,
  speaking report and `@tw-idle` line wrap at spaces (the speaking mark stays on the first row, the rows
  under it sit under the words) and end in `…` only when the box is full, and a glance
  list row of several words wraps under its own text when the free rows then hold the whole row, however it ends
  (a row of 60 cells or more is cut to 60 and an `…` when read, and still wraps); a word wider than the box takes the
  middle cut on its own and the row keeps its other words. A row the free rows cannot hold whole, and a row of one
  word, take the middle cut. A list row with a head and a body (below) wraps its body under where the body
  started, and ends it in `…` when the free rows run out. Free rows go to the lines from the top, so the
  report lines above the list wrap first. Near with the live view on and a borderless block do not wrap. Controls in text become spaces (tmux turns an ESC into one before the map reads it, so what follows
  an escape shows as text), runs of white space squeeze to one, nothing is evaluated.
- **Names.** The older options keep their underscores (`@tw_status`, `@tw_status_text`,
  `@tw_status_at`, `@tw_note`, `@tw_wake`); new ones take hyphens (`@tw-meters`, `@tw-focus`,
  `@tw-idle`, `@tw-widget`, `@tw-glance-far`, `@tw-glance-mid`, `@tw-origin`, `@tw-parent`, `@tw-place`). Renaming the old ones would touch
  every harness config and `usage-watch` for no visible gain (decision 6 of the design
  note, kept as its author recommended).

## Scope: window, pane, and which pane speaks

tmux gives a user option to a window or to a pane. A pane reads its own value, else
its window's. The map reads every pane's value (it used to read only the window's first
pane's, review L4), so:

- A **window-wide** value (`tmux set -w`) reads back on every pane of the window. The
  map treats it as one report and picks no pane out.
- A **pane** value (`tmux set -p`) is that pane's own, and wins for it.
- `tireless-watcher hook` sets its report on its own pane (`-p`), so several agents in
  one window each keep theirs.

**The speaking pane.** A window has one voice. Among its live panes with a state, the
most pressing state wins, in this order: `wait`, `fail`, `work`, `sleep`, `done` (the order of
`Priority` in `palette.go`). The newest report breaks a tie (its `@tw_status_at`; a
report with none counts older than one with it). A tie in that too goes to the earlier
pane in the window's layout order. One exception to the order: a `work` report whose own
`@tw_status_at` is 15 minutes old or more (`stuckWorkAfter`) ranks just below `done`. A working
agent re-stamps its report at every tool call, so a stamp that old means the pane's agent has
started nothing for that long (killed, out of usage, or in one very long call); tmux gives no
per-pane activity time, so the stamp is all the map has. Such a pane speaks only when no live pane
has a `done` (the window's stale-work rule then judges it), and it no longer counts as working for
the ready line. A `work` report with no stamp cannot be aged and is never stuck. A dead pane speaks
only when no live pane has a state. The window's state, colour, age and note are the speaking pane's.

A `sleep` report ranks below work and above done: a window whose agent said it rests until a time says more
than a finished one, while a pane that works or waits in the same window still speaks first. Its wake time
(`@tw_wake`) passing makes it *overdue*, which ranks just above it (see "Sleeping" below).

**The headline** is the window's one line, on the far card (over up to two rows), the
mid card's title bar, and the sidebar's second line. **Doing, else ready, else did:**

1. *doing*: the speaking pane's `wait`, `fail` or `work` line (`@tw_status_text`, else
   `@tw_note`). A working pane with no line of its own (what Claude's and Codex's bare
   hooks send) keeps the headline: `<its program> working` (the program is the pane's command, but see "A version is no command" below);
2. *ready*: the window's `@tw-idle` line, drawn exactly as the program wrote it (the map adds no label), **only when no live pane
   is working** (Bob, 2026-11-26: a card must not read as working on what is merely next);
3. *did*: the speaking pane's `done` line.

A ready line outranks a done line. Under a `wait` or `fail` headline, while nothing works, the
far card shows the ready line dimmed below it. The speaking pane's box on a mid card carries a `◆`
and its full text when other panes say something else. Each pane's own box keeps its own
`@tw-idle` line.

A card has a headline only where it has a state to put it beside: not on a dead window, not on a
stale work report, and not while a detected wait outranks the hook, at the far and mid levels alike
(`chromeFor` decides, once). A window whose speaking pane set `@tw-widget` has no text headline on
its far card, only its meters (and the lines of any pane that has a glance); its mid title bar carries the text as for any pane, and its sidebar
row (which draws no meters) carries it as its second line (Bob, 2026-11-27).

## Background jobs keep a window working

*Added 2026-11-28 (`background-job-keeps-working`), from Bob: "the TW window reports as done even when
it's check is running".*

A bare `hook done` (the Stop hook's) first looks for the agent's background jobs. If any still run, it
reports `work` with the note `background job` (or `2 background jobs`) instead of `done`. How it knows,
with one bounded `ps -A -o pid= -o ppid= -o command=`:

- **The agent** is the hook's nearest ancestor whose command is Claude Code's (`claude`, or node running
  `claude-code/cli`).
- **A background job** is a child of that process whose command line sources one of Claude Code's
  shell snapshots (`shell-snapshots/snapshot-`): the shell each Bash command runs in. MCP servers,
  `caffeinate` and other children run none. The hook's own ancestors are left out, so a hook run from
  such a shell does not count itself.
- **What clears it.** In Claude Code a job's end starts a new turn at once (its completion
  notification), and that turn's `work` and its Stop report the real state; seen live, the turn's
  `work` landed within a second of the job's end. As a fallback, the hook starts a detached watcher
  (`hook await-jobs`, its own session) that looks every 2 s and, once every job has ended, reports
  `done`, but only if the pane still holds the report the hook wrote (`work`, its `@tw_status_at` and
  its note), so a newer report wins, even one in the same second. It also checks that once a minute
  and leaves when the report has been replaced, and gives up after 24 hours, leaving the report as it
  is.
- **It never goes stale.** A `work` whose note is the background-job note is exempt from stale work
  (five minutes with an idle agent or no output): a long check behind an idle prompt is the point.
- **An agent's own report still wins:** a noted `wait`, `done` or `fail`, or a sleep still ahead, is
  kept as before, ahead of this check.

A process an agent leaves running with `&` from a foreground Bash call was seen once (2026-11-28, a
subshell sampler) to keep that call's shell alive, so it counts as a job too until it ends. That reads as working, which is true of the window, but a
dev server left that way keeps it working until it stops.

Tested on macOS with Claude Code (2026-11-28, this repository's own session: the Stop hook during a
background `sleep` reported `work|background job`, and the hook's parent was `claude` itself). The
watcher was seen live leaving on a replaced report; its `done` is covered by tests in-process only,
since each live job's end started a new turn first. **Untested:** Linux (the `ps` form is the one
procps takes; the snapshot path is assumed the same) and Codex, which runs no snapshot shells: with
no Claude ancestor the check finds nothing and `hook done` behaves as before.

## Sleeping

A program that goes quiet until a known time says so, and the card shows it (Bob, 2026-11-27, with the
coordinator's pane waiting out a usage reset: "it would be great if in this instance, the coordinator agent
pane made it clear it was sleeping and when it would wake up").

    tireless-watcher hook sleep <until> [note]

It sets, on the caller's own pane: `@tw_status sleep`, `@tw_wake` (the wake time as Unix seconds), `@tw_note`
and `@tw_status_at`. Every other `hook <state>` and `hook clear` unsets `@tw_wake`. `<until>`, one argument:

| Form | Examples | Reading |
|---|---|---|
| clock time, local | `15:20`, `3:20pm`, `3pm` | the next such time; one already past by less than 5 minutes (`sleepGrace`) counts as just passed (overdue at once), so a stale `15:18` written at 15:20 does not sleep for a day |
| duration, with a unit | `25m`, `1h30m`, `90s` | from now |
| RFC 3339 | `2026-11-27T15:20:00+11:00`, `2026-11-27T15:20+11:00` | as given (the seconds are optional) |
| Unix seconds | `1795836000` | as given (ten digits or more; a shorter number is no time) |

An `<until>` the hook cannot read, one more than 366 days ahead (`maxSleep`: a Unix time in milliseconds, say),
or a `sleep` with none, sets nothing: the hook stays silent, as it does for any argument it does not know. The map
reads a `@tw_wake` already set that far ahead as no wake time (`asleep`).

**How a program goes to sleep.** Send `tireless-watcher hook sleep <until> [note]` as the turn's **last tool call**,
then end the turn. Claude Code's and Codex's `PreToolUse` hook sends `hook work` before every tool call, so any
later call clears the sleep; and a foreground `sleep` inside a tool call is capped at minutes (blocked outright in
Claude Code), so waiting in the same call does not work either. The Stop hook's bare `done` at the turn's end keeps the
sleep while its wake time is ahead, and the woken session's first `hook work` clears it. What wakes the session is
outside the map (a scheduled wake-up, a groundhog item, Bob).

**What the card says.** A sleeper takes the mark `😴` (ASCII `Z`; `💤` stays with the detected idle agent), a violet
hue, and its own count in the bar. The age slot, which holds a hook state's age, holds the countdown instead: hours
and minutes left (`0:42`, at least `0:01`; `2d` from 24 hours). The headline starts with the wake time, so a cut takes the
note and never the time: `till 15:50 · usage reset` (`till Sat 15:50` when it is not today). Far shows the mark on its title row
and, in its body, the countdown alone on the first row and `till 15:50 · usage reset` (cut to the row) on the second
(with room for one row only, `0:42 · till 15:50 · usage reset` cut to it); mid carries them on the
title bar (`0:42 · till 15:50 · usage reset 😴`); the sidebar row carries `0:42 😴` on the right and `till 15:50 · usage reset`
under the name. A folded row rolls its sleepers up as `asleep`. Sleep is never work: the bar counts it as its own state.
The countdown comes from the stored wake time and the clock at each redraw: no tmux call and no timer of its own; the
card redraws when the minute changes. While Bob is in a window the map draws nothing, and redraws at once on his return.

**How it ends.** The next `hook work` (a harness sends it at the first tool call or prompt after waking), any other
state, or `hook clear`. A bare `hook done` (the Stop hook's) keeps a sleep only while its wake time is still ahead: a Stop
after the wake time means the agent ran a turn past it. **When the wake time passes** with no new state, the card reads
*overdue*: `⏰` (ASCII `o`), an amber hue, the age slot `+4m` (the whole minutes past; blank under a minute) and the headline
`since 15:50 · usage reset` (the mark and `+4m` say overdue, so the word does not take the title bar's room; a far card
says it on its first row: `+4m overdue`, then `since 15:50 · …`). It means the program should be awake and has said nothing. It is not work and not stale
work; it ranks just above `sleep` and counts apart in the bar. A `sleep` with no readable `@tw_wake` reads `asleep` and is
never overdue. A pane's box takes its mark and hue from its own report alone: an overdue sleeper's neighbours keep theirs, and a
sleeper that goes overdue without being the window's speaking pane turns ⏰ in its box when the card next redraws (at the
speaking pane's next minute at the latest).

A hand-set `@tw_status sleep` reads the pane's `@tw_wake` as it stands, so one left by an earlier sleep (only `hook` unsets
it with the status) reads as overdue at once: a program that sets the options by hand sets or unsets both together.

## What the map reads

| Option | Scope | Format | Limit | Set by (as of 2026-11-26) | Shown |
|---|---|---|---|---|---|
| `@tw_status` | window or pane | `wait`, `work`, `done`, `fail` or `sleep`; spaces and case ignored | closed set | `tireless-watcher hook`; by hand; `usage-watch` | colour and mark at every zoom, the bar's counts |
| `@tw_status_text` | window or pane | text; only with a state | 120 cells kept | by hand; `usage-watch`. **Not** `hook` | the headline; a box's spare row |
| `@tw_status_at` | window or pane | Unix seconds, greater than 0 | one integer | `hook`; `usage-watch` | the age, stale work (`work` older than five minutes with no output), and a `work` pane's place in the order of speaking (15 minutes or more ranks below `done`) |
| `@tw_wake` | window or pane | Unix seconds (ten digits or more), or an RFC 3339 time with or without seconds; read only with `@tw_status sleep` | one value; more than 366 days ahead reads as none | `hook sleep <until> [note]` (Unix seconds); by hand | the sleeping card: the countdown, `till 15:50`, and overdue once it has passed. Anything else leaves a `sleep` with no wake time: `asleep`, no countdown, never overdue |
| `@tw_note` | window or pane | text | 80 cells kept | `hook <state> [note]`, `hook sleep <until> [note]` | the headline when there is no status text; the pane's box at mid and near |
| `@tw-idle` | pane (a window option reads back on every pane; the first live pane's line in layout order is the window's) | text, the program's own idle line ("next: fix-flake +2", "3 new"), drawn as written with no label added | 120 cells kept | easyloom, easyhog, easymoot (to set; not yet) | the headline when no pane is working and nothing else is being done; a box |
| `@tw-widget` | pane | any non-blank value | none | `usage-watch --display` (since ai-kit `d1c0330`, 2026-11-27) | that box shows only what its program publishes; the far card shows only its meters, and any glance lines; its sidebar row says the text |
| `@tw-meters` | pane | `label:value[:line];…`, value 0 to 100 or `?`, line 0 to 100 | 8 meters, labels 8 cells | `usage-watch --display` | far body, boxes at mid and near |
| `@tw-glance-far` | pane | the badge line: entries `role:text` separated by `;`, roles `ok busy hold bad other quiet` (see "Glance" below) | 8 entries, 16 cells each | easyloom, easymoot, easyhog (to set; not yet); by hand | the head row of the pane's box at mid and near, in place of its title, repository and branch, and command; drops entries from the end to fit; the pane's one line on a far card (its list does not show there) |
| `@tw-glance-mid` | pane | the list: the same entries, one a row | 16 rows, 60 cells each | as above | the rows under the head row in the pane's box at mid and near with the live view off (a row with a ` › ` has its head in a column and its body after it); the last row reads `+N` when rows run out; on a far card only a list with no badge line shows, as one row of marks |
| `@tw-focus` | pane | `x,y,w,h` or `x,y,w,h,1`, whole cells | read only on the alternate screen | easyloom, easymoot, easyhog | which part of its screen a live near box shows |
| `@tw-origin` | window | a window ID (`@12`) | one ID | ai-kit's orchestrate and coordinate skills (the map writes none) | where a new card is placed; and, for a window with no `@tw-parent`, the tree: the root of its chain is its parent (the walk stops at a window that declares a parent) |
| `@tw-parent` | window | a window ID (`@12`), or the word `none` | one ID or `none` | the map's `C` and its sidebar drag and drop; any program that spawns windows it wants nested | the tree: the sidebar nests the window under its parent, the parent's state includes its descendants (watching), the window's title shortens against the parent's name. `none` declares the window top-level whatever its `@tw-origin` chain says (see below) |
| `@tw-place` | window | `<side>:@12` or `<side>:@12/<step>`: side `right-of`, `left-of`, `above` or `below`; step `right`, `left`, `up` or `down` | one request | `tireless-watcher place`; the map's `c` and `C` (`right-of` only); by hand | the map moves the card once, 4 cells from the named card (level with its top for `right-of` and `left-of`, its left edge for `below` and `above`; left and above may land at negative cells), stepping it on while that spot is taken: `below` and `above` step right, `right-of` and `left-of` down, unless a step is named; then unsets it |

Commands the map's binary offers programs: `tireless-watcher hook wait|work|done|fail
[note]`, `hook sleep <until> [note]` (below) and `hook clear` (a pane's report), `place <window> --right-of|--left-of|--above|--below <origin> [--step right|left|up|down]`,
`cards [--json]` (the cards file, version 1), `--print-hooks claude|codex` (prints
settings, edits nothing). `hook` exits 0 whatever happens and bounds its one tmux
process to a second. A bare `hook done` (what a harness's Stop hook sends) leaves a
`wait`, `done` or `fail` that carries a note on that pane: an agent reported it
itself that turn, and a `sleep` whose wake time is still ahead (or has none). The next `hook work` clears it.
While the agent's background jobs run, a bare `hook done` reports `work` instead (see "Background jobs keep
a window working" above); that check adds one `ps`, bounded to a second too. Whenever `hook` writes or clears a pane's
report it also unsets the window's `@tw_status`, `@tw_status_text`, `@tw_note` and
`@tw_status_at` (and `@tw_wake`) in the same tmux call. Before one-voice-per-window it wrote those window
options, and a window-level report it left would otherwise read back for ever on every
pane that runs no hook. So a hook report supersedes a window-wide value, and a program
that owns a window-wide report (`usage-watch`, which rewrites it each reading) should keep
a window of its own. When installing the first build that has this, restart the map: an
older map reads only each window's first pane.

The map also reads, with no option, the pane's screen (the agent detectors, off by
default): rules that read Claude Code and Codex screens and a worker's `WORKER DONE:`
or `WORKER WAITING:` line. Programs owe the map nothing for that.

**A version is no command.** tmux reports Claude Code's version (`2.1.332`) as the pane's command. A command
made of digits and dots only is never shown as it is (Bob, 2026-11-27: "i don't know what 2.1.332 is or why i'm
seeing it"). Where the map knows the program (its agent detector takes such a command for Claude Code), a
box's command line and a working pane's headline say `claude`, and `claude exited` for a dead pane; where it
does not, a live pane's box has no command line (a dash, when it would be left with no line at all) and a
dead pane's says `exited`. tmux also names a window after its command until someone renames it, so Claude Code
started with no name gives a window called `2.1.332`: its card title, sidebar row and palette rows then say
`claude` (a window someone named keeps its name). The card filter, the rename prompt and the detectors still
read what tmux gave.

## Glance: a program's own view of itself in its box

*Added 2026-11-27 (`glance-in-boxes`; Bob's design picks of that morning are in the coordinator's
`glance-mini-interface-design`). The guide for programs adopting it, with examples a test runs, is [glance.md](glance.md) (`glance-guide`, 2026-11-27).*

A program tells the map what to draw of it inside its own pane's box, in two pane options, each
optional on its own: `@tw-glance-far`, a **badge line** (a label and a few marked counts), and
`@tw-glance-mid`, a **list** (one row per thing). Set them on `$TMUX_PANE`, guarded on `$TMUX`, set
again when they change, unset when empty and on exit. The map never sets them and never sorts them.

```sh
tmux set-option -p -t "$TMUX_PANE" @tw-glance-far ':loom;busy:◐ 2;ok:● 1;hold:‖ 1'
tmux set-option -p -t "$TMUX_PANE" @tw-glance-mid 'busy:◐ tour-polish;ok:● selection-set;hold:‖ stall-leftovers'
```

**Entries.** Each option holds entries separated by `;`, each `role:text`, split at the **first**
colon (a later colon is text). A program replaces `;` in its own text. The text has controls turned to spaces
(tmux does that to an ESC before the map reads the value, so `\e[31m` shows as ` [31m`: send plain text)
and white space squeezed, like every line the map draws.

| Role | Use it for | Colour on the box (256-colour index) | Default mark | `TW_MARKS=ascii` |
|---|---|---|---|---|
| `ok` | as meant: ready, ticked here, current | 115 green | `●` | `*` |
| `busy` | in hand now | 110 blue | `◐` | `>` |
| `hold` | paused, parked, blocked | 179 amber | `‖` | `=` |
| `bad` | failed, broken, needs repair | 210 red | `✗` | `x` |
| `other` | someone else's: outside, tended | 141 violet | `◇` | `^` |
| `quiet` | idle, not ready, unknown, old | 245 grey | `○` | `-` |

Role words ignore case and spaces. An **empty** role (`:loom`) draws plain and dim: a label, a heading,
a count in words. An **unknown** role, or an entry with no colon, draws plain, with no mark of its own, so a
later map may add roles. **Always write the colon**: the part before the first colon is the role, so text
that holds a colon and has no role loses its head (`10:52 standup` draws `52 standup`, `http://x` draws
`// x`, the `//` as its mark); put the role, or an empty one, in front (`:10:52 standup`). The role is not a window
state: a glance never sets a window's colour or mark, never counts in the bar and never speaks the headline.
`@tw_status` alone does that.

**The mark** is the text's leading run of characters that are no letter, no number and no space, when that
run is at most two cells wide (`◐` in `◐ tour-polish`, `●?` in `●?1`). It takes the role's colour; the rest
of the text follows it in the box's ink. With no such run the entry has no mark of its own, and a known role
draws its default one, so colour never stands alone and with `NO_COLOR` the marks carry the meaning: `busy:2`
draws `◐2`, `ok:ready` draws `● ready`. A mark the program writes draws as written; `TW_MARKS=ascii` changes
only the default marks. A letter or a number is never a mark, so a word of any length is
text. A run of three cells or more is text too. A mark written against its count and one spaced from it draw
the same: `busy:◐ 2`, `busy:◐2` and `busy:◐10` all draw `◐` and the count, so a count may grow to any size.
In the badge line a mark and a count join (`◐2`); a mark and a word stand a space apart (`● ready`); a list
row always has the space. The text of an empty-role or unknown-role entry draws in its own ink, and so does its
mark, if it has one (`:+7 more` marks `+`). There are no right-hand notes: `|` is text and draws as written
(an earlier design sketch ended a row `|next`; nothing reads it), and there is no cursor row.

**Head and body** (`glance-head-and-body`, 2026-11-27). The first ` › ` (U+203A with a space either side) in a list
row's text ends its **head**; the rest is its **body**. Nothing else about the entry changes (`role:text`, `;` between
entries, the mark, the 60 cells counting head and body together). A row with no ` › `, or with nothing before it or
after it, has no head and body and draws as written. Only a box lays the parts out (a far card's rows and the sidebar's
marks read the whole text). In a box the heads form a column as wide as the longest head, up to a third of the box's
text width, and every body starts two cells after the column's widest head; a head longer than that cap takes the room
it needs on its own row, its body two cells after it, and the other rows keep the column. A body wraps at spaces onto
the box's empty rows, under where it started, and ends in `…` when they run out; a word wider than the room takes the
middle cut. Where a head, two cells and the body's first word (as much as 10 cells of it) cannot stand side by side, in practice a quarter-width box, the head stands alone on its row
and the body wraps under it on the empty rows after; with no empty row the head is cut in the middle (a name) and the body
at its end (prose) on the one row, or, where the row cannot keep a cell of body and its `…`, the head alone (cut in the middle). An older map draws the row as written, `ai-kit › reviewing it`, which still reads
(the tolerance rule). [glance.md](glance.md#a-head-and-a-body) has the checked examples and sketches.

**Limits.** The badge line keeps 8 entries of 16 cells, and the list 16 rows of 60 cells, each cut with
`…` (a list row in the middle, see "Text is cut where it is drawn"); the map reads the first 8 KiB of an option.

**Where it draws.**

- **Mid, and near with the live view off.** A pane with a glance shows it in its own box. The badge line is
  the head row, bold, with the active marker and the state mark where they sit for any box. **A glance
  replaces the default lines** (Bob, 2026-11-27: "a glance overrides the default mid and far views"): the
  pane's title, its repository and branch (or directory) and its command do not show, with a list or with a
  badge line alone (ai-kit's easyloom with an empty queue publishes `:loom` and no list: its box shows
  `loom` and nothing else). What stays is what says the pane's state: the active marker and the state mark,
  and the pane's own meters and report lines (`@tw-meters`, its speaking report, status text and note).
  The head row comes first, then those lines, then the list. When the pane has a list, the list replaces its
  `@tw-idle` line too. A pane with only a list starts the list at the head row. A box too short for the list drops rows from the bottom, so the head row outlasts
  the list; when it cuts rows, the last row shown reads `+N` (N counts the rows left, itself included, and
  any beyond the 16 kept), unless that would leave a lone row, which shows as itself.
- **Near with the live view on.** The badge line heads the live screen, where the title did. The list does
  not show; the pane's own title, repository and command give way to the badge line as they do in a box. A
  pane with only a list keeps the head line it has without a glance.
- **A borderless block** (a box under 6 cells wide or 3 high) draws the badge line alone, in the block's one
  ink. A pane with only a list draws as it does without one: a list that is not drawn replaces nothing.
- **Far cards** (33% and below: they have no pane boxes) show **one line per glance pane**, drawn on the box's
  dark ground (so the six colours read as they do in a box), in the panes' layout order, under the card's
  headline (Bob, 2026-11-27: "the far glance should be one line per app"). The line is the pane's badge line.
  A far card never shows list rows; this replaced the rows dealt to panes in turn by `glance-on-far-cards`.
  The body's rows go, in this order: the headline's first row (as before); one meter row, if the window has
  meters (as before); every glance pane's badge line; the one row of each pane with a list and no badge line;
  then the headline's second row, its ready line, and the rest of the meters. A short card gives rows up in
  the reverse order, the headline's first row last. A pane with no `@tw-glance-far` has no badge line: its one
  row shows the marks of its entries side by side (`●●◇◇ +2`) when it has more than one entry and at least one
  mark; the `+N` counts the marks that did not fit, the entries with no mark (a heading, a label) and the rows
  past the 16 kept, and with no room for one mark and that count it is the count alone. A list of one entry
  draws that entry. A list of labels only has no marks, so it draws its first row, ending in a dim `+N` that
  needs a band of at least 6 cells and the cells of N's digits. A window with no glance pane draws exactly as
  before.
- **A pane with no glance** (the default, Bob 2026-11-27: "the application should be closer to the header";
  folder and branch "bottom-aligned"). A box shows the pane's title, meters, report lines, then its command
  close under the header, then its status text when there is a row to spare, and its repository and branch
  (or directory) last: on the box's bottom row when the box has rows left over, right under the others when
  it has none. A short box drops its status text first, then this line. The status text, in a row left spare, sits right under the
  command, not at the foot. A borderless block draws its lines from the top, with
  no bottom row for it. A far card draws none of these lines for any pane (its
  body is the headline, the meters and the glance lines), so a glance replaces nothing there: a pane with a
  badge line and no list shows the badge line alone, and a plain pane adds no line.
- **The sidebar's second line** stays the window's headline. With no headline it shows the first glance
  pane's badge line in one string (`loom ◐2 ●1 ‖1`, cut to the row), and when no pane has a badge line, the
  first list's marks side by side (`●●◇◇`, with the same `+N` as a far card's strip). A widget's row keeps the text its program published, as before. A
  glance never makes a headline: the title bars and the far card's headline row stay as they were.

**Scope.** The map cannot tell a window's value from a pane's own in the one `list-panes` it reads, so a value
that repeats an earlier live pane's, word for word, is taken to be the window's and draws once, on the first live
pane. So: a window-wide value (`tmux set -w`) draws once; a global one (`set -g`) draws on the first live pane of
every window; and two panes of one program that publish the *same* glance show it once, on the first. A
window-wide badge line beside a pane-scoped list on another pane draws on both, since the pairs differ. Set the
option on the pane (`-p`) and give each pane's glance something of its own. A dead pane's glance is ignored.

**The glance file** (`glance-for-any-program`, 2026-11-28, on its branch; [glance-file.md](glance-file.md)).
A pane that has neither option, by any scope, may have its glance in a file instead,
`<state>/glance/<server PID>/<pane ID>`, where `<state>` is the map's state directory
(`${XDG_STATE_HOME:-~/.local/state}/tireless-watcher`); `tireless-watcher glance-path [-t pane]` prints it and makes its
directory; `tireless-watcher glance-check [-t pane]` prints how the map parses that file (each entry's role,
mark, head and body, what is ignored or changed and why) and the map's own drawing of the pane as a 30-cell box and
as a far card, read-only, and exits non-zero when there is no file, no entry, or a file older than the server. A file whose modification time is before the server's `#{start_time}` (read once, at the map's
start) is ignored: it is an earlier server's whose PID this one reuses. Its first line is read as `@tw-glance-far`, its
later non-blank lines, joined by `;`, as `@tw-glance-mid`, then parsed as the options are. The map lists the
directory once per reading, opens only files named for a live pane of the session, rereads one only when its
size or modification time changed, and reads at most 16 KiB of it. Control characters become spaces and `\r\n`
ends a line. A pane's options, when it has either by any scope (pane, window, session or global), win and the file is
not used. A file is one pane's by
its name, so the scope rule above (a value repeating an earlier pane's draws once) does not apply to it.
The map never writes, moves or removes a glance file; there is no expiry by age. A file glance whose modification
time is 5 minutes (`glanceStale`) or more before the map's clock draws its age, dim, after the badges on its box's
head row (`glanceAge`: whole minutes `12m`, then hours `2h`, then days `3d`; never on a far card, and never for the
options); its room is kept before the badges', which drop from the end for it, unless that leaves the first badge
under 6 cells, when the age goes instead (`glance-age`, 2026-11-28).

**A program that dies without clearing its glance** leaves it where it was, as `@tw-meters` does: the map only
reads, and nothing clears a glance but its program, so after `kill -9` the pane keeps its last badge line and
list, and a box with a list no longer shows the command line that would give the pane away. A program should clear
both options on every way out it controls.

## What the map ignores

An option that is not in the table. A `@tw_status` that is not one of the four words, and
with it the text beside it. A `@tw_status_at` that is not a positive integer (the age then
runs from when the map first saw the state). A `@tw-meters` entry that does not parse; the
rest still draw, and a value with no entry that parses draws as if unset. A `@tw-focus` that
does not parse, is empty or lies outside the pane. A `@tw-origin` that is not a window ID, or
names the window itself or a window off the map. A `@tw-parent` that is not a window ID, names
the window itself, a window that has gone or one off the map: the window then belongs to the root
of its `@tw-origin` chain, else it is top-level. The one value that is not ignored although it names no window is `none`
(exactly that word, spaces around it allowed): the window is then top-level and its `@tw-origin` chain is not
consulted, and a chain that reaches it stops there, as at any window that declares a parent. It exists because
unsetting `@tw-parent` cannot say "no parent": a window with an `@tw-origin` chain falls back to the chain's root. Programs
may write it too. A parent that would close a loop (A under B under
A, or a `@tw-parent` whose own origin chain leads back) is never followed: a loop of declared parents
falls back to each member's chain root, and where a declared parent's own chain leads back the declared
link stays and the chain-derived one goes, so a loop never hangs the map. The map reads the chain with a bound, so a very long or
looping chain costs a fixed number of steps. A `@tw-place` that is not one of `right-of:@N`, `left-of:@N`, `above:@N` or `below:@N`, with an optional `/right`, `/left`, `/up` or `/down` (a
request is spent once read, understood or not). An empty or blank `@tw-idle` or `@tw-widget`. `@tw-next`, which an earlier map read as `next: <line>`, is retired (Bob, 2026-11-28: no older installs): the map does not read it, and a pane that sets only that shows nothing of it.
A `@tw-glance-far` or `@tw-glance-mid` that holds no entry with text (empty, only `;`, `role:` with no text); the rest of an option still draws around a bad entry. Past the limits above, entries and bytes. A dead pane's meters, text, idle line, widget flag and glance.

## What the map writes

On **Bob's windows** (the tool does not own them) the map writes three options and nothing
else:

- `@tw-place`, a window option on a window made with `c` or `C`, asking for its card to sit right of the
  selected window's (`c`) or of the card at the end of that window's row (`C`); the map then applies
  and unsets it, as it does for `tireless-watcher place`. With `TW_NEW_WINDOW_PLACEMENT=free` it asks
  for nothing;
- `@tw-parent`, a window option, through one function (`setParentArgs`): on a window made with `C`, naming the
  window that was selected; and on a window whose sidebar row Bob drags, naming the row it is dropped on
  (the window becomes that window's child) or, dropped on the list's foot, `none` (top-level). A drop on the
  window itself or on one of its own descendants, or on the parent it already has, writes nothing;
- it unsets `@tw-place` once it has moved a card.

Neither `c` nor `C` writes `@tw-origin` (it would read as belonging), and `c` writes no `@tw-parent`:
a window made with it is top-level.

On Bob's request, and only then, it also acts on his windows and clients:

- it moves his session's current window to follow selection (`select-window`) and enters a window
  natively (`switch-client`);
- it makes a window (`new-window -d`, from `c`, `C` or the palette's New window), in his
  session, in the selected card's directory, and tags it as above;
- it renames a window (`rename-window`) from the card's title-bar menu or the palette's Rename window;
- it kills a window (`kill-window`) from the title-bar menu or the palette's Kill window, after he confirms;
- it detaches his client (`detach-client`) for "Quit and detach", and switches it to another session
  (`switch-client`) for the palette's session rows.

On **resources it owns**, which go when the map quits: a session `tw-map-<instance>` with a window
`watcher`, and on that session the options `key-table`, `prefix None`, `prefix2 None`, `status off`,
`mouse off`; on that window `@tw_map_scope` and `@tw_map_instance`; session environment
`TW_MAP_SCOPE`, `TW_MAP_HOST`; the hook `client-session-changed`; a key table `tw-map-<instance>`
and a wait channel `tw-map-wake-<instance>`. On disk it writes under its state directory: a lock,
`layouts/<key>/layout.json` and `cards.json`.

It never moves or reparents a pane, edits Bob's tmux configuration or global key tables, and removes
only what he asks it to (a window he confirms killing) or what it made (its host session, key table
and wait channel).
