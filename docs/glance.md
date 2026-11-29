# Glance: how a program draws itself on the map

*Written 2026-11-27 (`glance-guide`), from the map as it stood after `glance-in-boxes` and
`glance-on-far-cards`. Bob asked for it that morning: "tireless watcher should document this
interface so other tui applications can easily be adapted."*

This guide is for the author of some other terminal program who has never seen the map. It
teaches how to make your program show a small view of itself on a tireless-watcher card, by
setting two tmux options. The contract itself (every limit, the ignored values, the scope
rules) is the "Glance" section of [interface.md](interface.md); this guide links to it and
does not repeat its tables. Where the two disagree, the contract and its tests win.

Every block and table below is checked. `internal/canvas/glanceguide_test.go` runs each shell block
on a private tmux server, builds and runs the Go example against one, renders the sketches
through the map's own drawing code and compares them character for character, and feeds each
"you write / it draws" row to the parser. If a change to the map makes the guide wrong, that
test fails.

## 1. What glance is, and when to use it

tireless-watcher draws every tmux window as a card on a canvas you can pan and zoom. Without help a
card shows what tmux knows about each pane: its command, its directory, its title. A program knows
much more about itself than that: "2 jobs running, 5 passed, 1 failed", and which jobs. **Glance** is how a program tells the map, in two tmux
options on its own pane, what to draw of it inside its own box:

- `@tw-glance-far`, the **badge line**: a label and a few marked counts, on one row (`jobs ◐2 ●5 ✗1`);
- `@tw-glance-mid`, the **list**: one row per thing (`◐ build-docs`, `✗ deploy-staging`).

Both are optional, each on its own. There is no socket, no library and no version, so any language
that can run `tmux set-option` can adopt it. A program that sets them runs the same with no map,
no tmux or an older map. The map reads them in the one `tmux list-panes` call it makes each
second, so a program that sets them costs the map no extra process.

**Or write a file.** A program that would rather make no tmux call at all, or an agent or wrapper
publishing for a program it cannot change (nano, htop), writes the same entries to a plain text file
for the pane instead: its first line the badge line, the rest the list. [glance-file.md](glance-file.md)
is the one page it needs. The options, when the pane has either by any scope, win over its file.
`tireless-watcher glance-check [-t pane]` shows how the map parses a pane's file and draws it.

**Which form to use.** The map reads several options. They answer different questions, and a
program may set several at once:

| You want to say | Use | Where it shows |
|---|---|---|
| the window's state: working, waiting, done, failed | `@tw_status` (by `tireless-watcher hook`) | the card's colour and mark, the bar's counts |
| the window's state: resting until a time | `tireless-watcher hook sleep <until> [note]` (`@tw_status sleep` and `@tw_wake`) | the card's 😴 mark and violet, the time left, `till 15:50`, the bar's own count; a glance beside it draws as usual |
| one line of what is happening now | `@tw_status_text` (or the note of `hook`) | the headline, a box's spare row |
| what the program does when idle, in its own words ("next: fix-flake +2", "3 new"; no label is added) | `@tw-idle` | the headline when no pane is working |
| gauges: a percent, perhaps against a line | `@tw-meters` | far bodies, boxes |
| "show only what I publish" (a program that is a gauge panel) | `@tw-widget` | the pane's box and the far card show only what it publishes |
| **a view of the program's own things: counts and a list** | **glance** | **inside the program's own box, and as a line on far cards** |

A glance **never sets a window's state**: a `bad:` entry does not turn the card red, count in the
bar or speak the headline. If your program also wants those, set `@tw_status` as well (Bob,
2026-11-25: "keep the two separate"). The roles below describe your entries, not the window.
A window asleep keeps its glance: the sleeping state and the countdown belong to the program's report, and the pane's glance rows draw as they do in any state.

## 2. Try it by hand

In a pane of a tmux window that the map shows (use `$TMUX_PANE`, which names the pane your shell
runs in):

```sh set
tmux set-option -p -t "$TMUX_PANE" @tw-glance-far ':jobs;busy:◐ 2;ok:● 5;bad:✗ 1'
tmux set-option -p -t "$TMUX_PANE" @tw-glance-mid 'busy:◐ build-docs;busy:◐ lint;bad:✗ deploy-staging;ok:● test-unit;quiet:○ nightly'
```

Open the map (run `tireless-watcher` in another window; the README's "Install" section has the
details) and step the zoom out with `-`. The sketches show a window of two panes, a shell on the left
and your program (`jobs`) on the right, as the map draws them (rendered by the test, not drawn by
hand). Set from your own shell, as above, the glance lands on the pane you typed in, which is usually
the window's active pane: its head row starts with `▸ ` (and the pane's state mark, if it has one), so
fewer badges fit than the sketches show. A smaller window makes a smaller card, with fewer rows. At 75%
the pane has a box, and the badge line stands where its title would, in place of the lines the map
draws for a pane that has no glance:

<!-- sketch: 75 -->
```text
╭────────────────────────────────────────────╮
│ @1 jobs                                    │
│ ▸ zsh                ┃ jobs ◐2 ●5 ✗1       │
│                      ┃ ◐ build-docs        │
│                      ┃ ◐ lint              │
│                      ┃ ✗ deploy-staging    │
│                      ┃ ● test-unit         │
│                      ┃ ○ nightly           │
│                      ┃                     │
│                      ┃                     │
│                      ┃                     │
│                      ┃                     │
│                      ┃                     │
│                      ┃                     │
│                      ┃                     │
│                      ┃                     │
│                      ┃                     │
│ /tmp                 ┃                     │
╰──────────────────────┸─────────────────────◢
```

The shell's own box has no glance, so it keeps what the map draws for a pane: its command at the top
and, on the box's last row, its directory (or repository and branch, in a repository). Yours shows
neither. A glance replaces those lines (see "You may set either alone" below). The
marks (`◐ ● ✗ ○`) carry the colour of their role: blue, green, red, grey. With `NO_COLOR` they
carry the whole meaning, which is why every role has a mark.

At 40% the boxes narrow. The row keeps the label and drops the badges that no longer fit whole.
A list row that does not fit is cut in the middle, keeping its start and its end (`deploy-staging`
reads `dep…ing`), because a name is told apart by both. When the box has empty rows below its
last line, a row of several words wraps onto them first, under its own text, and is cut only when
the rows run out or a single word is wider than the box:

<!-- sketch: 40 -->
```text
╭───────────────────────╮
│ @1 jobs               │
│▸ zsh      ┃jobs ◐2 ●5 │
│           ┃◐ buil…docs│
│           ┃◐ lint     │
│           ┃✗ depl…ging│
│           ┃● test-unit│
│           ┃○ nightly  │
│           ┃           │
│/tmp       ┃           │
╰───────────┸───────────◢
```

From 33% down a card has no pane boxes. Each pane with a glance gets **one line** instead, under the
card's title row: its badge line, and none of its list:

<!-- sketch: 33 -->
```text
@1 jobs
jobs ◐2 ●5 ✗1
```

Smaller still, the badge line drops badges from the end to fit, as it does in a box:

<!-- sketch: 25 -->
```text
@1 jobs
jobs ◐2 ●5
```

**Where else it shows.** On a near card (one drawn at least 44 by 14 cells, at any zoom, so the 75%
sketch above is one) with the palette's *Live near view* on, and always on the card that Fill or Focus
fills, the box shows the pane's live screen and the badge line heads it, where the title was; the list
does not show there. A box
too small for a border (a block under 6 cells wide or 3 high) draws the badge line alone, in one ink.
In the sidebar (`s`), a window with no headline of its own shows its first badge line as the second
line (`jobs ◐2 ●5 ✗1`), or, with only a list, the marks of its rows side by side (`●●◇◇`).
[interface.md](interface.md) holds the rules.

Take it away again:

```sh clear
tmux set-option -pu -t "$TMUX_PANE" @tw-glance-far
tmux set-option -pu -t "$TMUX_PANE" @tw-glance-mid
```

## 3. Two parts, two jobs

Design for the **badge line** first. It is the part that survives: it heads the box at mid and
near, it is the one line a far card shows of the pane, and it is the one thing a box too small for a
border still draws. Put a short label first, then the counts, most important first, because
badges that do not fit the row drop from the end. The head row also carries the active marker `▸` and
the pane's state mark, when it has them, so they take room from the badges. A glance from a file
(glance-file.md) that is 5 minutes old or more also ends its head row with its age, dim (`12m`, `2h`,
`3d`), and the badges drop to make room for it; the options carry no time, so theirs never do. A pane a quarter of its
window's width draws a box 4 to 9 cells wide (the `glance-in-boxes` review, 2026-11-27), so the label
may be all there is.

The **list** is for the things themselves: one row each, in the order you want them seen. The map
never sorts it. A box with little room drops rows from the bottom, so put what matters first. Keep
each row's start and its end distinctive, since a row too long for its room keeps both and loses its middle (`glance-…1-plain`). A row of several words wraps first, where the box has empty rows.

**A glance replaces the default lines.** A pane with no glance shows its command near the top of its
box and its directory (or repository and branch) on the bottom row. A pane with a glance shows its
glance in their place: the title, the repository and branch, and the command do not show, even beside a
badge line with no list. (Bob's example: a loom viewer with an empty queue publishes the badge line
`loom` and no list, and its box shows `loom` alone, not `ai-kit · main` and `easyloom`.) What the box
keeps is what says the pane's state: the active marker `▸` and the state mark on the head row, and the
pane's own meters, its note and its status text, which an agent's hooks set. So a glance has to say what
the program is. Set either option alone if you wish: a badge line alone is the head row; a list alone
starts at the box's head row and also replaces the pane's `@tw-idle` line. On a far card, a list with no badge line
gets one row, its marks side by side (`●●◇◇ +2`); with a badge line, the list does not show there at
all, so the badge line has to say what a glance at the whole card needs. [interface.md](interface.md)
has the details.

## 4. Writing entries

Each option holds **entries** separated by `;`. Each entry is `role:text`, split at the **first**
colon. A later colon belongs to the text. Pick the role by what the thing means:

| Role | Use it for | Default mark |
|---|---|---|
| `ok` | as meant: ready, ticked here, current | `●` |
| `busy` | in hand now | `◐` |
| `hold` | paused, parked, blocked | `‖` |
| `bad` | failed, broken, needs repair | `✗` |
| `other` | someone else's: outside, tended | `◇` |
| `quiet` | idle, not ready, unknown, old | `○` |

An **empty** role (`:jobs`) draws plain and dim: a label, a heading, a count in words. A role the
map does not know draws plain with no default mark, so a later map may add roles and an older one still
reads your entry. The colours are the map's choice (green, blue, amber, red, violet, grey as of
2026-11-27) and each clears 4.5:1 on the box's ground; the table in
[interface.md](interface.md#glance-a-programs-own-view-of-itself-in-its-box) lists them.

**The mark** is the text's leading symbols: the run of characters at its start that are no
letter, no number and no space, when that run is at most two cells wide. It takes the role's
colour. With no such run the map supplies the role's default. So you may write the mark yourself or
leave it to the map; they draw alike. A word is never a mark, however short. **A mark you write draws
as written**, also under `TW_MARKS=ascii`: that variable changes only the map's default marks (`●`
becomes `*`), so a program that wants ASCII marks writes ASCII marks itself, and the variable goes on
the map's own launch, not the program's.

<!-- check: badge -->
| You write | The badge line draws |
|---|---|
| `:jobs;busy:◐ 2;ok:● 5` | `jobs ◐2 ●5` |
| `:jobs;busy:◐2;ok:●5` | `jobs ◐2 ●5` |
| `:jobs;busy:2;ok:5` | `jobs ◐2 ●5` |
| `busy:◐ 10;bad:✗ 12` | `◐10 ✗12` |
| `ok:ready;hold:parked` | `● ready ‖ parked` |
| `quiet:●?1` | `●?1` |
| `:jobs;in progress` | `jobs in progress` |

A mark and a count join in the badge line (`◐2`) and a mark and a word stand a space apart
(`● ready`), whichever way you wrote them, so a count may grow to any size without changing how
it reads. A list row always keeps the space:

<!-- check: row -->
| You write | The list row draws |
|---|---|
| `busy:◐ build-docs` | `◐ build-docs` |
| `busy:build-docs` | `◐ build-docs` |
| `busy:◐2` | `◐ 2` |

An entry with no text (`busy:`) is dropped, and the rest of the option still draws around it.

### A head and a body

A list row can say **what** it is about and then **what is said of it**. Write the head, then
` › ` (a `›`, U+203A, with a space either side), then the body: `ok:ai-kit › reviewing it`. The
**first** ` › ` in a row's text ends the head; a later one belongs to the body. A row with no ` › `, or
nothing on one side of it, has no head and body and draws as written, as before.

<!-- check: split -->
| You write | The map reads |
|---|---|
| `ok:ai-kit › reviewing it` | `head ai-kit, body reviewing it` |
| `ok:ai-kit › reviewing › twice` | `head ai-kit, body reviewing › twice` |
| `busy:two words › the body` | `head two words, body the body` |
| `ok:ai-kit ›` | `no head` |
| `ok:› reviewing it` | `no head` |
| `ok:ai-kit>reviewing it` | `no head` |
| `ok:ai-kit - reviewing it` | `no head` |

In a box the map sets the heads in a column and starts every body after it, so a list of names and
what each is doing reads as two columns and the names cost one short column, not a prefix on every
row:

- The column is as wide as the longest head, up to **about a third** of the box's text width. Each
  body starts two cells after the column's widest head.
- A head longer than that takes **its own row's room**: its body starts two cells after it, and the
  other rows keep the column.
- A body wraps at spaces onto the rows the box leaves empty, under where it started, and ends in `…`
  when they run out.
- A head, two cells and the body's first word that cannot stand side by side (in practice a
  quarter-width box) **stack**: the head on its own row and the body wrapped under it, again onto empty
  rows. Where they fit, a head past the cap keeps form A, whole. A box with no empty row cuts a head in
  the middle (a name) and the body at its end (prose) on the one row. A short body keeps only its own
  width, so `easyhog › idle` stays on one row where `idle` fits.

A far card draws no list rows, so it is unaffected. An older map does not know the separator and draws the
row as written (`● ai-kit › reviewing it`), which still reads: that is the tolerance rule, so a program may
use it before every map has it. The 60-cell limit counts the whole row, head and body together.

```sh set
tmux set-option -p -t "$TMUX_PANE" @tw-glance-far ':listeners;ok:● 2'
tmux set-option -p -t "$TMUX_PANE" @tw-glance-mid 'ok:easymoot › reviewing the glance stitch;busy:easyloom › waiting on the coordinator for the review;quiet:easyhog › idle;hold:tireless-watcher › full check queued behind the other workers'
```

At 125% the box has room for the column and the long head's own row, and the bodies wrap under
themselves:

<!-- sketch: 125 -->
```text
╭─────────────────────────────────────────────────────────────────────────╮
│ @1 jobs                                                                 │
│ ▸ zsh                              ┃ listeners ●2                       │
│                                    ┃ ● easymoot  reviewing the glance   │
│                                    ┃             stitch                 │
│                                    ┃ ◐ easyloom  waiting on the         │
│                                    ┃             coordinator for the    │
│                                    ┃             review                 │
│                                    ┃ ○ easyhog   idle                   │
│                                    ┃ ‖ tireless-watcher  full check     │
│                                    ┃                     queued behind  │
│                                    ┃                     the other      │
│                                    ┃                     worke…         │
│                                    ┃                                    │
│                                    ┃                                    │
│                                    ┃                                    │
│                                    ┃                                    │
│                                    ┃                                    │
│                                    ┃                                    │
│                                    ┃                                    │
│                                    ┃                                    │
│                                    ┃                                    │
│                                    ┃                                    │
│                                    ┃                                    │
│                                    ┃                                    │
│                                    ┃                                    │
│                                    ┃                                    │
│                                    ┃                                    │
│ /tmp                               ┃                                    │
╰────────────────────────────────────┸────────────────────────────────────◢
```

At 75% the box is narrower: `easyhog  idle` still fits on one row, but `easymoot` and `reviewing` do not
fit side by side, so those rows stack:

<!-- sketch: 75 -->
```text
╭────────────────────────────────────────────╮
│ @1 jobs                                    │
│ ▸ zsh                ┃ listeners ●2        │
│                      ┃ ● easymoot          │
│                      ┃   reviewing the     │
│                      ┃   glance stitch     │
│                      ┃ ◐ easyloom  waiting │
│                      ┃             on the  │
│                      ┃             coo…tor │
│                      ┃             for the │
│                      ┃             review  │
│                      ┃ ○ easyhog  idle     │
│                      ┃ ‖ tireless-watcher  │
│                      ┃   full check queued │
│                      ┃   behind the other  │
│                      ┃   worke…            │
│                      ┃                     │
│ /tmp                 ┃                     │
╰──────────────────────┸─────────────────────◢
```

```sh clear
tmux set-option -pu -t "$TMUX_PANE" @tw-glance-far
tmux set-option -pu -t "$TMUX_PANE" @tw-glance-mid
```

**Always write the colon.** The part before the first colon is the role, so text that holds a colon
and has no role loses its head. Put the role, or an empty one, in front:

<!-- check: badge -->
| You write | The badge line draws |
|---|---|
| `10:52 standup` | `52 standup` |
| `:10:52 standup` | `10:52 standup` |
| `ok:10:52 standup` | `●10:52 standup` |
| `http://x` | `// x` |
| `:http://x` | `http://x` |

(`http` read as an unknown role, and the `//` that followed became a mark.)

**`;` ends an entry, so your own text needs it replaced** (a `,` does well). A value must never
end in `;`: tmux takes a `;` that ends an argument as its own command separator and strips it. That is
harmless here, since the entry it would end is empty, but a value of `;` alone fails.

**There are no right-hand notes.** `|` is ordinary text and draws as written: `ok:done | next` draws
`● done | next`. An earlier design sketch ended a row `|next`; nothing reads it. There is no cursor
row either; the map does not mark which row your program has selected.

The map cleans what it draws: runs of white space squeeze to one, and it cuts to the room it has (you
need not truncate, but you may). Nothing is evaluated: a tmux format in your value reaches the map as
written, and its `#{` then reads as a two-cell mark.

<!-- check: badge -->
| You write | The badge line draws |
|---|---|
| `:#{pane_id}` | `#{ pane_id}` |

**Send plain text, with no colour escapes.** tmux turns ESC and every other control character into a
space before the map reads the value, so `\e[31m` would show as ` [31m`.

## 5. Where to set it, and when

**On your own pane, guarded.** Set both options with `-p` (a pane option) and `-t "$TMUX_PANE"`.
Without `-t`, `tmux set-option -p` sets the active pane of the session's current window, which may
be another program's, in another window.
Guard on `$TMUX` and `$TMUX_PANE` and do nothing outside tmux, so your program runs the same
anywhere.

**Set it on change.** The map reads once a second, so writing more often adds nothing and costs a
tmux process each time. Remember what you last sent and send only the difference. Do your own
writes where they cannot stall your interface: a stopped tmux server holds a call open, so a program
with an interface of its own bounds each call with a timeout (the Go example does; plain `sh` has no
portable one, and the shell helper below does not).

**Unset it when it is empty, and on exit.** An empty option draws as unset, but an unset one is
cleaner. On every way out you control (a normal exit, an interrupt, a terminate) unset both. The
map only reads. Nothing but your program clears a glance, so after `kill -9` the pane keeps its last
badge line and list, and a box with a glance no longer shows the command that would give the program
away. Two things help: unset both options when you *start* (so a crashed earlier run leaves nothing),
and, when you start the program from a launcher script, unset them there after the program returns.

**Give each pane its own.** The map cannot tell a window's value from a pane's own in the one call it
makes, so a value that repeats an earlier live pane's word for word draws once, on the first. A
window-wide value (`set -w`) and a global one (`set -g`) therefore draw once, or on the first pane
of every window. Set it on the pane, and when two panes run your program, let each publish something
of its own.

### In shell

```sh clear guarded
set_glance() { # set_glance OPTION VALUE; an empty VALUE unsets it
  [ -n "$TMUX" ] && [ -n "$TMUX_PANE" ] || return 0
  if [ -n "$2" ]; then
    tmux set-option -p -t "$TMUX_PANE" "$1" "$2"
  else
    tmux set-option -pu -t "$TMUX_PANE" "$1"
  fi
}
clear_glance() { set_glance @tw-glance-far ''; set_glance @tw-glance-mid ''; }
trap clear_glance EXIT
trap 'exit 130' INT TERM

clear_glance  # on start, in case an earlier run died
set_glance @tw-glance-far ':jobs;busy:◐ 2;ok:● 5;bad:✗ 1'
set_glance @tw-glance-mid 'busy:◐ build-docs;busy:◐ lint;bad:✗ deploy-staging'
: ...run the program here, calling set_glance again when its state changes...
```

### In Go

A short publisher, standard library only. It sends nothing outside tmux, only what changed, and
nothing at all once `Clear` has run:

```go
// Package glance publishes a program's glance on tireless-watcher's map.
package glance

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Entry is one badge or one list row.
type Entry struct{ Role, Text string }

var names = [2]string{"@tw-glance-far", "@tw-glance-mid"}

// Publisher writes to the pane the program runs in. It writes nothing outside tmux.
type Publisher struct {
	mu     sync.Mutex
	pane   string
	sent   bool
	have   [2]string // what tmux holds
	closed bool
}

func New() *Publisher {
	p := &Publisher{}
	if os.Getenv("TMUX") != "" {
		p.pane = os.Getenv("TMUX_PANE")
	}
	return p
}

// Set publishes the badge line and the list. An empty one unsets its option. The first
// call states both, and repeats until both writes succeed, so a glance an earlier run
// left behind does not linger.
func (p *Publisher) Set(badges, rows []Entry) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pane == "" || p.closed {
		return
	}
	want := [2]string{join(badges, 8), join(rows, 1<<30)}
	ok := true
	for i, name := range names {
		if p.sent && want[i] == p.have[i] {
			continue
		}
		args := []string{"set-option", "-p", "-t", p.pane, name, want[i]}
		if want[i] == "" {
			args = []string{"set-option", "-pu", "-t", p.pane, name}
		}
		if tmux(args...) == nil {
			p.have[i] = want[i]
		} else {
			ok = false // try again at the next Set
		}
	}
	if ok {
		p.sent = true
	}
}

// Clear unsets both options and stops every later write. Call it on the way out.
func (p *Publisher) Clear() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pane == "" || p.closed {
		return
	}
	p.closed = true
	for _, name := range names {
		tmux("set-option", "-pu", "-t", p.pane, name)
	}
}

// join writes at most max entries, in the option's `role:text;role:text` form, and
// stops before the value passes the 8 KiB the map reads.
func join(es []Entry, max int) string {
	var parts []string
	size := 0
	for _, e := range es {
		text := strings.Join(strings.Fields(strings.ReplaceAll(e.Text, ";", ",")), " ")
		if text == "" {
			continue
		}
		part := strings.NewReplacer(":", "", ";", "").Replace(e.Role) + ":" + text
		if size += len(part) + 1; len(parts) == max || size > 8000 {
			break
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, ";")
}

func tmux(args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "tmux", args...)
	cmd.WaitDelay = time.Second // a stopped server holds the pipe open
	return cmd.Run()
}
```

Use it by making one in `main`, calling `Set` when your state changes and `defer p.Clear()`. A
deferred `Clear` does not run on `os.Exit`, `log.Fatal` or an unhandled SIGTERM, so catch the
signals (`signal.NotifyContext`) and call `Clear` before you exit:

```go usage
p := glance.New()
defer p.Clear()
p.Set(
	[]glance.Entry{{Role: "", Text: "jobs"}, {Role: "busy", Text: "◐ 2"}, {Role: "ok", Text: "● 5"}},
	[]glance.Entry{{Role: "busy", Text: "◐ build-docs"}, {Role: "ok", Text: "● 10:52 standup; later"}},
)
```

Call `Set` from a command or goroutine your interface does not wait on, not from its draw path.

## 6. What the map never does

- It **never writes your options.** It only reads. Clearing a glance belongs to your program.
- It **never sorts or reorders** your list, never picks a "most important" row for you, and never
  counts your rows beyond saying `+N` for those it has no room for.
- It **takes no click** on a glance. A click lands on the card, as anywhere on it, and a double-click
  enters the window in tmux; no row is a button, and nothing flows back to your program.
- It **never turns a glance into state.** A role is not a window state, and a glance does not set
  the card's colour, count in the bar or speak the headline (see section 1).
- It **never resizes the window** to fit your glance. The box is as big as the pane's share of the
  card, whatever you publish.
- It **draws nothing for a dead pane's** glance.

## 7. Limits

The badge line keeps **8 entries of 16 cells**, and the list **16 rows of 60 cells**. A longer entry is
cut with `…`. The map reads the first **8 KiB** of an option. Rows beyond the 16 kept are not
drawn but are counted: when the box runs out of rows, the last row shown reads `+N`. A box too short for the list drops rows from the bottom,
so the badge line outlasts the list. [interface.md](interface.md) has the arithmetic, including the
exception that a lone row shows as itself.

## 8. A checklist for adapting a program

1. Guard on `$TMUX` and `$TMUX_PANE`; set on `-p -t "$TMUX_PANE"`.
2. A short label first, then counts, most important first. Every count has a role.
3. Always write the colon. Replace `;` in your own text.
4. Send changes only.
5. Unset both options on start, when empty, and on every way out; unset them from a launcher too.
6. Leave state to `@tw_status`; use glance for the view.
7. Look at it: set the options by hand (section 2) and step the zoom from 100% to 25%. Then quit the
   map (`q`) and start it with `NO_COLOR=1 TW_MARKS=ascii tireless-watcher`, where the marks carry the
   meaning. Only the map's default marks turn ASCII (`*`, `>`, `=`, `x`, `^`, `-`); a mark your program
   writes stays as written.
