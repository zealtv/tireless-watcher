# tireless-watcher reference

The full behaviour of the map, for people and agents who want the detail. The short version is in the [README](../README.md).

# Getting started

Install Go and tmux, then run `make install` (defaults to `~/.local/bin`; put it on PATH).
Run `tireless-watcher` in any terminal: choose a session, or start in your current tmux session.
Optionally add `bind m run-shell -b 'tireless-watcher'` to your tmux config; `tireless-watcher --print-binding` prints it.
`tireless-watcher --help` lists every command and flag; `--version` prints the version (the
release's tag, or `dev` and the commit when built from a checkout). `tireless-watcher uninstall`
removes it again (see "Uninstalling" at the end).

**tmux 3.2 or newer.** At launch the map reads `tmux -V`, before it asks any server anything,
and below 3.2 it says which version it found and which it needs, and exits non-zero. The floor
comes from tmux's CHANGES file (read 2026-11-28): the launch needs `new-session -e` and
`display-message -d`, both new in 3.2, and everything else it uses is older (pane options and the
format regex 3.0, `#{q:}` 2.9, the `Any` key 2.8). The oldest tmux seen running it is 3.4 (Ubuntu's
package, on Linux, 2026-11-28); 3.2 and 3.3 have not been run. A build that names no number
(`tmux master`) is let through.

# tireless-watcher

From a plain terminal, the command uses tmux's default server and offers its
sessions plus **+ New session**. With no server it creates a session and opens
the map directly. Inside tmux, it uses that server and session without a picker.
Launching again returns to the existing map for that session. A cancelled
picker leaves tmux alone. The picker supports clicks, scroll, ↑↓ and Enter.

The command palette (`>`, below) has **Switch to session …** (one row for each
other session), **New session** (tmux chooses the name), **Back to tmux** (keeps the map
alive), **Quit to tmux** and **Quit and detach**: type a word or two of its name and press
`Enter`. Back and Quit show a tmux message explaining how to return. Prefix then `m` works after you install the optional binding; the
command also returns. Switching sessions closes the old session's map and
opens or reuses the destination's map.

`make install PREFIX=/some/prefix` installs to `/some/prefix/bin`;
`BINDIR` and `DESTDIR` are also supported. No tmux configuration is edited.
For a non-default server, use `tireless-watcher --socket NAME` or
`--server /absolute/socket/path` from a plain terminal. `--state /absolute/dir`
overrides the state directory (normally `$XDG_STATE_HOME/tireless-watcher`
when absolute, otherwise `~/.local/state/tireless-watcher`).
`--silence 30s` changes the quiet threshold.

**Settings from the environment.** Three environment variables change how the map draws and
places: `TW_MARKS=ascii` (one-cell ASCII marks instead of the emoji), `TW_NEW_WINDOW_PLACEMENT=free`
(a new window always takes the marked lane; the default is `right`), and `NO_COLOR` (any
non-empty value: no colour). Otherwise, inside tmux the map draws with at least 256 colours, whatever
the pane's `TERM` and `COLORTERM` suggest: tmux maps them to what the outer terminal shows, and
an older tmux's `TERM=screen` with no `COLORTERM` used to read as no colour at all. Set them in the shell you start `tireless-watcher` from, as in
`TW_MARKS=ascii tireless-watcher`: the launcher puts the ones that are set into the map's own
host session, because the map process reads its environment from tmux, not from your shell.
For the `bind m run-shell` binding, which runs under tmux's environment, set them there
(`tmux set-environment -g TW_MARKS ascii`) before pressing it. They take effect when a map
starts: launching again while a map is running returns to it unchanged, so quit the map (`>` `q` `Enter`) first.
A `TW_NEW_WINDOW_PLACEMENT` other than `right` or `free` stops the launch with an error.

A terminal-native overview map of the windows in one tmux session, for watching
many windows (many agents, say) at once. Each window is a **card** on a canvas you
can pan and zoom, showing its panes and their state in more detail the closer you
zoom. A double-click enters the window natively in tmux. A card is a drawing made
from tmux's own formats (`list-panes`: layout, command, title, path, state): the
map attaches no client to any window, reads pane content only for the live near view and
the agent detectors (both off by default, both through `capture-pane`), and **never changes a
window's size**. Bubble Tea v1.3.10 and lipgloss draw it. Pane layouts, programs and names remain
tmux's business. The map never moves panes or restarts their programs.

Build and check with Go 1.27.4 and tmux 3.7b:

```sh
go build ./...
go vet ./...
go test -race ./...
go build -o bin/tireless-watcher ./cmd/tireless-watcher
```

Try the fixture on macOS with Ghostty:

```sh
scripts/canvas-fixture tour
```

It builds into `.scratch/`, creates a unique private `tw-canvas-<id>` server
with `/dev/null` configuration and opens its own Ghostty instance. Seven windows
have different splits, pane counts, initial sizes and shell workloads; three
change continuously, one rings the bell after six seconds and one has a pane
that exits after twelve (the status colours below; the seventh card sits in a
third row, so drag empty canvas upward to see it). `TW_FIXTURE_WINDOWS=11` adds four
windows that each set `@tw_status` (wait, work, done, fail), the first also
ringing a bell, the last clearing itself after 25 seconds; 12 adds an agent-like
TUI (a coding agent's pane title and a redrawn spinner box, from plain shell); more
than 12 adds plain extra windows (20 is the size the CPU measurements use). No agent invocation or real working server is needed.
`start` prepares the same fixture without opening Ghostty and prints an attach
script. Commands accept the printed instance directory, defaulting to the last
instance created in this worktree:

```sh
scripts/canvas-fixture snapshot
scripts/canvas-fixture verify  # after quitting the map, before stopping fixture
scripts/canvas-fixture stop
```

**One idea (Bob, 2026-11-22): map mode is for overview and switching; focus is for
interacting with a window.** Cards are drawings, so no key and no mouse event ever
goes to a window from the map. Click a card and it is *selected*: it has a double
border and a `◆` in its title and the other cards dim. Selection also makes that window current in the source
session, while your client stays on the map, so the session's idea of the current window
follows the card. **Double-click** a card (or press Focus) and your
client switches to that window in plain tmux, at its own size, with its panes and programs
as they were; there prefix, copy mode and the mouse behave as always. Click empty space and nothing is
selected. Nothing is selected at the start. A small launch popup explains the
controls; the first click or key dismisses it and does nothing else.

**Entering waits about 350 ms.** With tmux's mouse on, tmux itself reads two quick clicks as a
double-click, but runs its `DoubleClick1Pane` binding only when its own timer (about 300 ms,
not configurable in tmux 3.7b) has run out, in whichever window is current then. Switching at
once would land that in your window (select-word, a copy into a tmux buffer, a flash of copy
mode, or a double-click sent to a program that asked for the mouse), so the map shows `→` on
the card and switches after the timer has run on the map. Focus enters at once.

**Keys on the map** (Bob chose this table on 2026-11-22: "Add hjkl and then keys
approved"). While the map is on screen no key reaches any window, so the map takes the
keyboard, and every key does what the mouse or a bar button already does:

| Key | Does |
|---|---|
| `← ↓ ↑ → / h j k l` | select the nearest card in that direction (by card centres; the first press, with nothing selected, picks the card nearest the middle of the view) |
| `Enter` | Focus: enter the selected card in tmux, as a double-click does (at once: a key has no double-click to wait out) |
| `n p, Tab, ⇧Tab` | select the next, previous window in the sidebar's order (the window tree, a family's windows after their parent, siblings by window index), wrapping; the same order whether the sidebar shows or not. While it shows, the windows of a family folded away are stepped over (the folded parent's own row is a stop); with it closed every window is a stop |
| `1–9` | select the card whose tmux window index it is, as `prefix 1`–`9` picks a window; `Enter` enters |
| `b` | **back** to the window selected before this one, however that selection was made (a key, a click, the sidebar). It puts the current window in its place, so pressing it again flips between two; a window that has left the map is skipped, and with nothing earlier it does nothing |
| `a` | the next window needing **attention**: waiting, then failed, then rung the bell, then done, and within a state in reading order. A window in the same state as the selection comes after it, so repeated presses walk every one and then start round again; with none it does nothing. A window whose panes have died, and a done that is only watching its workers, are left out |
| `u` | select the selected window's **parent** (`@tw-parent`, the tree the sidebar draws); a top-level window has none, and nothing happens |
| `Space` | **Fill**: the selected card centred, as large as fits with a cell or two of padding (no 100% cap), drawn live. Pressed again, it puts the camera back where it was before Fill (see "Views" below) |
| `f` | **Fit**: every mapped card, as large as shows them all (as the bar's Fit does; no 100% cap) |
| `+ - 0` | zoom in (`=` too, no Shift), zoom out, 100% |
| `⇧← ⇧↓ ⇧↑ ⇧→ / H J K L` | pan the view in a fine step (a twelfth of the screen's height, the same distance across); hold for a smooth pan |
| `Ctrl+⇧← ⇧↓ ⇧↑ ⇧→` | pan the view by a quarter of the screen |
| `/` | filter: type words and the cards that do not match (window name or index; pane command, title, repository, branch) dim; `↵` marks the first match, `Enter` enters it, `Backspace` edits, `Esc` clears. A separate input from the palette: `>` is text here |
| `v` | toggle the **live near view** (real screens in near boxes; the palette's "Live near view" row does the same) |
| `s` | open or close the **sidebar** (below); the bar's `◧` does the same |
| `c` | new **top-level** window: made in your session, detached, in the selected card's active pane's directory (the session default with nothing selected); its card appears beside the selected card and is selected, and you stay on the map. `Enter` enters it |
| `C` | new **child** window: as `c`, but the window is a child of the selected window (`@tw-parent`, see "The window tree" below) and its card lands at the end of that window's row. With nothing selected it makes a top-level window |
| `>` | open the **command palette** (below); `Esc` closes it. The palette's key is text inside the `/` filter, so `Esc` clears the filter first. No key reaches the map while your client is on another window |
| `?` | show this key table on the map; any key or click closes it |
| `Option+click` | **mouse, not a key** (see "A selection set" below): add a card to the selection set, or take it out; drag any selected card (its title bar, or Option + drag) to move them all |
| `Esc` | clear the filter, else the set (the primary stays), else the selection. It never quits |

The key table is the action table's rows (`actions.go`): the keys, the bar, the palette and `?`
all read one list (the title-bar menu takes its two labels from it), and a test holds this
table to it. **Letters look; they
don't change things** (Bob, 2026-11-26): a bare key may move the selection or the camera, mark
cards, open the map's own panels or make a window (`c`: a stray shell costs nothing to close).
It may not rename, kill, remove or send. Those take the palette (typed words, then `Enter`)
or a click, so a sentence dictated at the map renames nothing.

A selection by key is a click's selection: the card rises, your session's current window
follows (one `select-window` runs at a time, so a held arrow cannot leave tmux on an older
card). Unlike a click, a key selection also pans the view (zoom never changes): `Tab`,
`Shift+Tab`, `n`, `p` and `1`–`9` centre the card on the canvas, while the arrows and
`h` `j` `k` `l` pan only as far as it takes to show the card whole, so the view stays put
while you step between cards already on screen. `Space` fills the canvas with the selected
card. A click never pans.
Every key not in the table does nothing. Keys act only in map
mode: the palette, popup menus, launch popup and `/` input take them first, and a key that arrives while
your client is on another window is dropped.

| Pointer on | Left-drag | Scroll | Click |
|---|---|---|---|
| a sidebar row | **re-parent**: drop it on another row (makes it that window's child) or on the list's blank foot (top-level) | scrolls the list | **Fills** that window (selects it, centred and large); a quick second click **Focuses** it (enters it in tmux); **Option + click** toggles it in the selection set instead |
| a sidebar row's ▾ or ▸, or the cell left of it | | scrolls the list | folds or unfolds that window's children (selects nothing) |
| empty canvas | pan | zoom at the pointer (Shift: finely) | selects nothing |
| a card's body | pan | zoom at the pointer (Shift: finely) | selects it; **double-click** enters tmux (after a short wait: see below); **Option + click** adds it to the selection set or takes it out |
| a title bar | move the card (a selected card moves the whole selection set) | zoom | select it; **double-click** enters tmux; **right-click** opens the title-bar menu; **Option + click** as on a body |
| the ◢ corner (and the two border cells beside it) | resize the card (never the window); on a selected card it leaves the primary and the set alone | zoom | |
| a far card (zoomed out) | move | zoom | double-click enters tmux |

**A selection set** (Bob, 2026-11-26 and 11-27; his model is TouchDesigner's, one primary window plus a set).
The *primary* is the selected card above: the one the keys, Focus and your session's current window follow.
**Option + click** on another card (or on its sidebar row, which selects and Fills nothing) adds it to the *set*
and the primary stays; Option + click on a member takes it out. The click counts when you let go, so an
**Option + drag** is not a click: on the primary or a member it moves the whole selection, anywhere else it
pans. A member draws with a heavy frame and a `◇` (the primary keeps its double frame and `◆`) and is not dimmed
(unless a `/` filter says it does not match), and its sidebar row takes a darker form of the primary's
highlight. Zoomed out, where a card has no frame, a set marks the primary `◆` and each member `◇` at the start
of the card's title row (a card alone in its selection draws as before). **Drag the title bar of any selected
card** (the primary or a member) and every selected card moves by the same distance, each on its own and rising
above the others as one dragged card does: moving a parent never takes its children (use the set for that). A
body drag of a member still pans, as on any card. A **plain click** on any card returns to a single selection
(the clicked card); a **click on empty canvas** empties the set and keeps the primary, and with no set it
selects nothing, as before. Keys and menus that act on "the selection" (`Enter`, `Space`, `c`, `C`, rename,
kill, the card's acknowledgement) take the primary only. `Enter` leaves the set as it was; a corner resize
acts on its one card and leaves the primary and the set alone; `Esc` clears the set first, and a second `Esc`
the selection; a selection by any other key, a sidebar row click, a plain click or a new window returns to a
single selection and so ends the set.
Option is the modifier because Bob's probe (2026-11-27, Ghostty inside tmux, MacBook trackpad) found Shift
clicks never reach a program (Ghostty keeps them for its own text selection), Ctrl's press is taken by
tmux's default binding, and Option's press, drag and release arrive. Only Ghostty has been probed, and
there is no key that adds a card to the set. Option + right click is tmux's own menu, so only the left button is
the map's. An Option click that misses every card changes nothing. Box select and operations on the set (kill,
re-parent) are not built.

**Long window names** (Bob, 2026-11-23: "Drop shared prefix"). A title that fits is drawn whole. One that does not
keeps the part that tells windows apart: a window whose name starts with its **parent's** name (its parent in the
window tree, below: the window its `@tw-parent` names, else the root of its `@tw-origin` chain) and a separator
(space, `-`, `_`, `/` or `:`) drops that shared part, so
`workbench-dev moot-archive-dm-presence` draws as `moot-archive-dm-presence`, then ends in `…` if still too long. With
no parent or no shared prefix, the name is cut in the middle (`my-very-l…indow-name`). Only the drawn title changes;
the window keeps its full name in tmux.

**The title-bar menu** (Bob, 2026-11-22: "a right click in the topbar of window"). A
right-click on a card's title bar (a far card's whole face counts as one) selects the
card and opens a small menu hanging from the pointer, styled like the palette:

- **Rename window**: the popup turns into an input, prefilled with the window's name.
  `Enter` saves it with `rename-window`, `Esc` cancels; `←` `→` `Home` `End`, `Backspace`,
  `Delete` and `Ctrl+U` edit. An empty name does nothing, and an unchanged one just closes. The card
  title follows at once, and the layout keeps the card's place under the new name.
- **Kill window**: the same popup asks "Kill window?" with the name and a warning that
  the window's programs end with it. The question takes no letters, because the map owns
  the keyboard and text meant for an agent's pane arrives one key at a time (the review
  of 2026-11-25 killed windows by typing `next year`). The arrows move between the
  buttons (not `Tab`: a shell line typed here by mistake ends in one) and `Enter` confirms: on `Kill window` it runs `kill-window`, on `Cancel` (where
  the cursor starts, so a stray `Enter` is safe) it closes. Any other key, `Esc`
  included, closes the question without acting. A click on a button works too.
  The card then goes as any closed window's does. If it is the **last window in your
  session** (as of the map's latest read), the question says "Last window: ends the session
  and closes the map." and still defaults to Cancel; the kill is not blocked.

Both commands name Bob's window by its exact ID, qualified by his session (`$1:@7`), never
by name, and run off the event loop; the map then reads tmux at once. A window that has
already gone is never an error: the card goes. `Esc` or a click outside closes the menu (that
click does nothing else); a right-click on another title bar moves it there. The palette's
**Rename window** and **Kill window** rows open the same popup already at the input or the
question, for the selected card; `r` and `x` are no longer keys on the map (decision 32,
2026-11-26), though inside the open popup they still choose its two rows.
A right-click anywhere else (a body, a border, the corner, empty canvas, the bar) does
nothing, as before. tmux reads window names as formats and stores a backslash doubled, as it does
for a hand-typed `rename-window`; the map escapes `#` so a name such as `#(command)` or
`#{pid}` stays literal.

The middle button pans over empty canvas and cards. A horizontal wheel (a
sideways trackpad swipe) pans sideways; with Shift held it does nothing, so the
sideways events a trackpad mixes into a Shift scroll don't jitter a fine zoom. Each wheel
burst keeps the axis of its first event until 200 ms pass with no wheel event: a scroll
zooms and drops the sideways strays a trackpad mixes in, so the view doesn't drift, and a
swipe pans and drops its vertical strays, so the zoom doesn't jump (Bob, 2026-11-28; from
the 2026-11-25 probe). A drag needs two cells of travel before it counts,
so a click's wobble moves nothing; a drag whose release is lost ends at the pointer's
last position on the next press, key, window blur or button-less motion.

**When tmux stops answering, and small terminals.** tmux gets three seconds to answer each
read. If it does not (the server is stopped or swamped), the map keeps what it shows, puts
`tmux is not answering (n of 5) · retrying` at the right edge of the top bar, with the view and
zoom controls slid left of it (cut short beside the buttons on a narrow terminal, and in their place under about 80 columns), and reads again at
the next pulse; one answer clears the notice. Only five timed-out reads in a row end the
map, and then the tmux message line on your client says why for ten seconds. An answer
from tmux that says the session or server has gone, or a host record that changed hands,
ends it at once. A terminal under 40×12 gets `Terminal too small` and the size it needs
instead of the map; the map keeps running and draws itself when the terminal grows. Meanwhile
`>`, then `q`, then `Enter` (or `detach`, `back`) still leaves the map, as the notice says, and the map keeps checking
with tmux that it still owns your client.

**If the map process is killed** (`kill -9`, the out-of-memory killer, a fatal error), the host
pane runs `serve; rescue`, so the pane outlives the map just long enough for `rescue` to put
your client back on the window it came from, show `tireless-watcher stopped unexpectedly` on
its message line, and remove the map's own session and key table. Your tmux config does not
change this: with `detach-on-destroy` at its default your terminal stays attached, and with
`remain-on-exit on` it is not left on a dead pane. A launch also removes any `tw-map-<24 hex>`
key table whose session has gone (by that exact name shape only). `cards.json` is left, as
the `cards` command already treats a file whose writer has died.

**Known accessibility limit:** freely panning the camera, moving cards and resizing
still require dragging. Fit and choosing a window offer useful views, but there is
currently no click-only alternative for those layout actions.

Tool-owned buttons and palette rows activate on left release over the pressed target.
Moving away or losing the release cancels; right and middle buttons do not activate them
(a right press opens the title-bar menu only over a title bar).

**Top bar**, and nothing else on it. The two buttons that open a panel are at the left; the
view and zoom controls sit at the right, and the counts after them, flush right (Bob,
2026-11-27, about 14:00: "move the indicator emojis to the right of the zoom controls"):

```
 ◧    ❯                          Focus   Fill  Fit   −   100%   +   ⏳1 ❌1 🔔1 💀1
```

- `◧` opens and closes the sidebar, as `s` does (Bob, 2026-11-26); it is drawn lit while
  the sidebar shows, and under 80 columns, where none can show, it opens the command palette
  (a reading for Bob: the ≡ menu it used to open there is gone). While the `/` filter is
  open its input sits after the two buttons, with how many cards match.
- `Focus` enters the selected window natively in tmux, at your client's own
  size. The map keeps running with its camera and arrangement intact. The tmux
  message line explains how to return using your binding or the command.
  Focus is greyed out when nothing is selected.
- `Fill` and `Fit` are two of the map's three views (below); the one that is on is
  drawn reversed. `Fill` is Space (the selected card, large and live), `Fit` is `f` (every
  card). Fill does nothing with no card selected.
- `❯` opens the command palette, as the `>` key does. It needs 44 columns, so a narrower
  terminal (a 40-column one, say) drops it from the bar; the key stays. `+ New` left the bar
  on 2026-11-26 (Bob: "that will get subsumed by the palette"): a new window is `c` and the
  palette's **New window** row.
- `−` and `+` have padded, separated click targets; the `100%` readout resets zoom. The
  readout has a fixed four-cell field, so no button of the group moves while you zoom.
- Right of the zoom controls, the number of windows in each state that has a mark, zeros left
  out. Active and quiet are not counted there. The controls slide left to make room, in a
  field that grows to the widest counts seen and shrinks only when you resize the terminal,
  so no button moves when a count appears, goes or gains a digit, or while you zoom; a narrow
  terminal drops the counts first. The stall notice takes their place.

**The sidebar** (`s`, or the bar's `◧`; Bob, 2026-11-26). A column of the windows down the
left of the map, 28 columns wide by default (drag its divider to resize it, 16 to 60 columns; the width is saved), two lines a window:

```
tw orch              3m 🔨 │
fix 3 of 9: wrapper for t… │
tw workers           4m ⏳ │   the selected row: its state's colour, reversed
run tests? race suite, 2 … │
```

The first line is the window's name (no index number, no marker column, no reserved slot: Bob,
2026-11-27), then its age and state mark, in the state's colour; the second is its headline, dim: the same line the far card carries (a dead window and
a stale report have none). A window with no headline whose program publishes a glance (below) shows its badge line
there (`loom ◐2 ●1 ‖1`), or, with only a list, the list's marks side by side (`●●◇◇`). A widget's far card draws its meters alone, but its row has no meters,
so it says the text its program publishes (`@tw_status_text`: `5h 23% · wk 46%`). Windows list as the **window tree** (below): a
window's children nest under it, siblings in window-index order; windows off the map
are not listed. When the list outgrows the height each window folds to its first line, and past
that the list scrolls.

```
▾coordinator         3m 🔨 │   a window with children carries ▾ (open) or ▸ (folded)
 fix 3 of 9: wrapper for … │
 ▾orch-a             4m ⏳ │   its children's rule (├ └, │ down a family) is in its own colour
 │run tests?               │
 │├worker-1          1m 🔨 │
 ││building…               │
 │└worker-2          1m ❌ │
 │ linting                 │
 ▸orch-b                   │
  +3 · 1 fail · 2 work     │   a folded one says how many lie below, and in what state
scratch                    │   a top-level window with no children starts at column 0
```

- **A click on a row Fills that window** (the Fill view: the card selected, centred, as large
  as fits with a little padding, drawn live) and a quick second click on the same row
  **Focuses** it, entering it in tmux after the same wait the cards' double-click makes. Like
  the bar's buttons a row acts when the button is let go on it; moving off it cancels.
- **The columns are as dense as they read** (Bob, 2026-11-27: "a lot of wasted space to the left of
  the sidebar items ... parenting should be communicated in a denser format"; he picked this form
  from the captures at 17:09). A top-level window with no children starts at column 0; a
  top-level parent has its ▾ or ▸ at column 0 and its name at column 1; each level down starts
  its name one cell right of its parent's name (to column 6; a row deeper than that shares column 6 and draws no rule of its own, since its connector would join the wrong rows), with
  that parent's glyph in the cell left of its own name. A thin tree rule draws a family in the
  one cell a level: `├` on a child with siblings below it, `└` on the last, `│` down the cell
  of a family that goes on; a parent's glyph takes its connector's cell. Each parent's children
  draw their rule in that parent's own muted colour (one of six, handed out in tree order, none
  a state's colour), so two families side by side read apart; with no colour the rule is plain.
  The headline line starts under the name, never further right, and the rule goes on down it.
- **Click ▾ or ▸**, or the cell just left of it, to fold or unfold a window's children (a
  top-level parent's glyph is at column 0, so it has the one cell); the click selects nothing. A folded window
  shows `+N` for the N windows below it at any depth, then how many of them are in each state that has
  a word, the most pressing first (`+4 · 1 wait · 1 fail · 2 work`). In a crowded one-line list only the
  count (`name +4`) fits. Selecting a window (a click, a key, a new window) unfolds the families it sits in, so
  the selection always shows; a fold made after stays. The folds last as long as the map runs and are not saved.
- **The selected card and the selected row are one selection**: the selected row is drawn in
  its state's colour (reversed), with no marker column: the highlight alone shows it (with no
  colour at all, in reverse video), and a selection made by key scrolls the list to show it.
- **Drag a row to re-parent it** (Bob, 2026-11-26: "maybe we can draw and drop them in the sidebar").
  Drop it on another row and that window becomes its child (`@tw-parent` set to it); drop it on the
  list's **foot** and it becomes top-level (`@tw-parent` set to `none`, which beats an `@tw-origin`
  chain). The foot is every sidebar cell below the last row: the blank space, the "Off the map" line
  and its names, and the layout notice. **A list that fills the whole height, with nothing off the map
  and no layout notice, has no foot**, so no drop makes a window top-level then (make room, or fold a
  family). While you drag, the row under the pointer shows `→` (or `✗` when the drop would be refused) over its first cell
  and the foot shows `→ top level`; the drop lands only where the mark showed, so if the list changes
  under a held pointer, nothing is written. A drop is refused (nothing written) on the window itself, on
  one of its own windows, and on a window that would lose its own place (in a row tagged only with
  `@tw-origin`, a drop on a later window of that row); a release anywhere else cancels. A parent dragged
  moves alone: its children stay under it. (Bob, 2026-11-27, "accept as is": in a row tagged only with
  `@tw-origin`, the windows after the dragged one are chained to it, so they go with it, to a new
  parent or to the foot; one tagged with `@tw-parent` stays where it is.) The card does not move on the map, and a press that does not
  move is still a click. The list does not scroll by itself while you drag, and a scroll ends the drag
  with nothing written: scroll first. Esc, any key, or losing focus ends it too.
- **Scroll over the sidebar** scrolls the list, never the zoom. Clicking blank sidebar does
  nothing.
- **It takes columns from the canvas, never from your windows.** Fit, Fill, panning and
  every click measure the canvas to its right. Opening or closing it under Fit or Fill makes
  that view again for the new width, and a free camera keeps every card where it stood on the
  screen. Under 80 terminal columns it folds itself away (the setting is kept), and the
  bar's `◧` then opens the command palette, so it never looks dead; `s` only flips the
  setting there.
- **The foot.** Under the list: **Off the map (N)**, one line, folded until it is clicked;
  open, it lists those windows a line each, and a click on a name puts that window back on
  the map and selects it (beyond what fits, the palette's **Add to map: …** rows reach the
  rest). Under it, the layout's warning (the ones the ≡ menu used to carry: "Layout reset",
  "Layout not saved: …"), wrapped to three lines. The list takes the lines the foot leaves.
- **Saved with the layout.** `layout.json`'s `"sidebar": {"open": true, "width": 28}` holds
  whether it is open and its width in columns (16 to 60; anything else means 28). With no
  entry it is closed. The state belongs to the session's layout (the layout directory is
  keyed by the tmux socket and session name), so each session's map remembers its own
  sidebar. Drag its divider to set the width; to edit the file instead, do it **with the
  map stopped**, since a running map writes its own state over an edit at its next save.

**Agent detectors (optional, off by default).** With the palette's **Agent detectors** row
switched on, the map reads each pane that looks like Claude Code or Codex and marks
what it is doing, from its screen. This is for watching many agents at once: a card
shows the state of its most pressing pane, each pane's box shows its own, and the top bar
counts them.

| State | Mark and colour | What the screen shows |
|---|---|---|
| waiting | ✋ pink | an approval or confirmation prompt, or `WORKER WAITING:` on the screen |
| done | 🏁 mint | `WORKER DONE:` as the last marker, nothing busy |
| working | 🌀 sky blue | the agent's busy line (`✻ Frosting… (2s · …)`, `Working (`, `esc to interrupt`) |
| idle | 💤 muted teal-grey | an agent at its input box, nothing running, no marker |

These differ from the hook states' marks and hues on purpose (⏳🔨✅ and nearby colours): the map read
the screen, rather than the program saying so. Rank: dead panes, then waits from hooks or detectors, then other hook states,
then detected done and working, the bell, detected idle, stale work, quiet and active.
On a card, the most pressing pane sets the mark: waiting, done, working, idle.

- **Switching on.** The palette row switches every detector on or all off; the layout file's
  `"detectors": {"claude": true, "codex": true}` (state directory, `layouts/<hash>/layout.json`)
  switches them one at a time, and is read at start. Absent or false means off. With
  detectors off nothing agent-specific runs and no extra capture happens.
- **What counts as an agent pane.** The pane's command or title says so (tmux reports Claude
  Code's version, such as `2.1.330`, as the command; its title starts `✳ `), or, on a
  screen read within the last second of output, the screen does (`Claude Code v…`, `⏵⏵`,
  `manual mode on`).
- **Cost.** Detection reuses the screen cache (`Tile.Screens`) the live near view fills. A pane an
  enabled detector accepts is captured wherever its card is, at most once a second and only
  after its window shows output, with every due pane of a second in one tmux process, off the
  event loop (the same rules as the live near view, `snippet.go`). Nothing is captured while your client shows another window.
  `worker-result.md` of the `agent-detectors` stitch has the measured CPU.
- **Verified against.** Real recorded screens: Claude Code 2.1.330 (`internal/canvas/testdata/agents/claude-*.txt`) and Codex 0.169.0 (`codex-update-prompt`, `-idle`, `-working`, `-working-command`, `-done`, `-idle-after-done`). Not yet recorded for Codex, and so synthetic in the tests and unverified: a command-approval prompt, a `WORKER WAITING` marker and `Waiting for background terminal` (`codex-approval`, `codex-waiting-marker`, `codex-background-wait`, headed SYNTHETIC).
- **Rules.** `internal/canvas/detect.go`: a port of `ai-kit/tools/pane-watch` as of its commit
  `e54d8ab` (2026-11-18), with the departures written beside the code (no baseline to
  count markers against, so a marker above a newer prompt is stale; no `-J` join, so a marker
  must start its line). A detector is a `Detector` (name, candidate by command and title, state
  from command, title and lines); add one to `Detectors`.
- **Limits.** States are read from the visible screen, so a prompt scrolled out of view is
  not seen, and a marker stays "done" until a newer turn replaces it. A pane narrower than about
  40 columns can cut a busy marker (pane-watch's own lesson).

**The command palette** (Bob, 2026-11-26; design note 2.6). `>` opens it (it was `:`, as in the
easy apps, easyloom's read 2026-11-26; Bob, 2026-11-27, chose the ❯ button and wrote "> is good - but means we should change the palette shortcut to match. i'll do a follow up with the easy apps to bring them in line later"), and it took over everything the ≡ menu's
actions did. The window list went to the sidebar, and the menu is gone.

```
 ┌ ❯ re▏ ──────────────────────────────────────────── 3/10 ┐
 │ ▸ Rename window                          ◆ tw workers   │
 │   Remove from map                        ◆ tw workers   │
 │   Live near view                         off            │
 └ ↑↓ choose · Enter run · Esc close ──────────────────────┘
```

Type words to filter: every word has to begin a word of a row's name or of its other words,
in any case (so `leave` finds Quit, and `it` finds nothing in "title"); a word of the name
outranks one of the other words. `↑` `↓` (or `Tab`, `Ctrl+P`, `Ctrl+N`) choose, `Enter` runs, `Esc` closes. The
query edits like the rename input (`←` `→` `Home` `End`, `Backspace`, `Delete`, `Ctrl+U`,
`Ctrl+K`). The mouse works: click a row (it runs on release), click outside to close, scroll to
move the choice. Like easyloom's, nothing is chosen until you type or move, so `>` then `Enter`
does nothing. While it is open it takes every key, so letters are text, not commands.

Each row says what it acts on: the window rows (**Rename window**, **Kill window**, **Remove
from map**) name the selected window (`◆ name`) and are greyed, with "select a window first",
when none is selected; the switches show their state. The rows:

- **Rename window** and **Kill window** open the title-bar menu's input and its question
  (kill keeps its confirmation, and starts on Cancel). **Remove from map** leaves the window's
  panes and programs running; it comes back from the sidebar's foot or **Add to map: …**.
- **New window** (`c`): what the key does, below.
- **Add to map: name**, one for each window off the map.
- **Switch to session name**, one for each other session; **New session** (tmux chooses the name).
  Choosing one closes this session's map and opens or reuses the destination's.
- **Agent detectors** (`on`, `off` or the names of those on) and **Live near view** (`on`, `off`).
- **Back to tmux** (keeps the map running), **Quit to tmux**, **Quit and detach** (returns
  there and detaches that client; a later attach returns to ordinary tmux). What was `Ctrl+]` `q`
  is `>` `q` `Enter`. `Ctrl+]` itself went on 2026-11-27 (Bob: "drop ctrl + ]", then "Remove everywhere"): it opened the palette from the map and the filter and closed it again, and no tmux binding went with it, since the map never made one.

Navigation, zoom and entering are not on the palette; they stay on keys and the pointer. The
layout's warning shows at the foot of the box when there is one. A row of the action table
(`actions.go`) marked `listed` shows here, in the table's order after the window rows; the
rows that depend on tmux (Add to map, Switch to session) are built in `paletteAll`.

The key **New window** (`c`) and the palette's row run one action:

- **Where.** `new-window -d -P -F '#{window_id}'` in your session, qualified by its ID
  (never the tool's view session). `-d` keeps your client where it is; no window is resized.
- **Start directory.** `-c` the selected card's active pane's current path; with nothing
  selected, the session's default.
- **Placement.** With a card selected, the same tmux command line sets `@tw-place` on the
  new window to `right-of:<the selected window>` (`new-window … \; set-option -w -t <session>:<index> @tw-place right-of:<@id>`),
  so its card lands beside the selected card (see `place` below); the map applies the request and unsets
  the option. It sets no `@tw-origin`, so the window is **top-level** in the tree: `c` makes a window
  that does not belong to the selected one. It is made at
  one past the session's highest window index, so the `set-option` names it for certain; unlike
  tmux's own `prefix c`, it never fills a gap in the numbering. With no selection there is no
  tag and the usual placement applies.
- **`C`** is the same as `c` with one difference: the window is made a **child** of the selected window. The
  command line sets `@tw-parent` on it to that window's ID, and `@tw-place` to `right-of:` the card at the end of
  the selected window's row (its rightmost child, else the window itself), so the new card lands after its
  siblings. It sets no `@tw-origin`: `@tw-parent` alone says whose the window is. With
  `TW_NEW_WINDOW_PLACEMENT=free`, neither `c` nor `C` asks for a place and the card takes the free lane.
- **After.** The map stays on screen and selects the new card once it appears, as a click
  would: your session's current window follows (`select-window`, no client switch). There is
  no name prompt; rename it from the palette.

The map host lives in a tool-owned session; its keys go straight to the map
(`key-table` on the host, prefix off), and the source session's options, windows and
bindings are untouched. The map has no
input routing: keys and mouse events never reach a window. An exiting pane closes with
its window's last pane, as in plain tmux; the tool sets no `remain-on-exit`.
Selection, world geometry and the viewport have independent state. Window additions,
removals, renames, pane changes and status appear within about a second. While your
client is away in plain tmux the map does not poll: a hook on the map's own host session
signals a tmux wait channel when a client arrives, one idle `tmux wait-for` child wakes the
map, and it reads tmux and redraws (about 50 ms after you are back, without a key or click;
your first key or click also counts as being back). A slow read every five seconds covers a
detach or a vanished server. On the map the one-second heartbeat reads tmux once a second in one
tmux process; the renderer runs at 30 frames a second. Resizing the outer terminal clips the canvas without resizing anything.

Positions and sizes live in the layout file described below.

**Views: Fill, Fit, Focus** (Bob's names, 2026-11-26: "fit fits all windows to the screen,
fill centres one window with padding, focus enters tmux"). Three ways to look at the
map, nearest last:

- **Fit** (`f`, the bar's Fit, a double-click on empty canvas): every mapped card, centred, at
  the largest zoom that shows them all. It no longer stops at 100%: a few small cards fill
  the screen. The top of the ladder (800%) and a card's drawn-size limit still apply.
- **Fill** (`Space`, the bar's Fill): the selected card centred, as large as fits with two
  columns and a row of padding, no 100% cap. A 54×16 card on a 176×44, 200×55 or 250×70
  terminal comes out at about 244%, 313% and 406% (it was 100% on all three). The filled
  card **draws live** (its real screen, as the live near view does) even with that toggle
  off, and only that card is read: a quiet window a capture a second, a busy one about four
  a second. Measured on 2026-11-26 on a private server, 60 s each, the map's CPU as a share of
  one core: the free map idle 0.9% (7 and 15 cards); Fill on a quiet window 1.1%; Fill on a
  window printing ten lines a second 3.3% (7 cards) and 3.0% (15). The tmux server's CPU did
  not move. To measure again: `TW_MEASURE_FILL=1 TW_MEASURE_SECONDS=60 go test -count=1 -run
  TestMeasureFillCPU -v ./internal/canvas` (without `-race`).
- **Focus** (`Enter`, double-click, the bar's Focus): enter the window natively in tmux.

Views stick. In Fill, choosing another window by key (the arrows, `h` `j` `k` `l`, `n`/`p`,
`Tab`, `1`–`9`, a new window made with `c`) fills that one. Any manual pan or zoom (wheel,
drag, `+` `-` `0`, the pan keys, the bar's `−` `+` and `100%`) drops to the free map where you
are, and so does `Esc` (nothing selected, nothing to fill). `Space` again puts the camera back
where it was before Fill (in Fit, back to Fit), so Space works as a peek. A key selection
that moves the camera in Fit also ends Fit. The bar shows which of Fill and Fit is on.

Every measurement of the canvas (its size, where the bar ends and it starts, what
pointer cells mean) goes through `canvasRect` in `internal/canvas/zoom.go`, so a sidebar
can later take columns from it in one place.

**Zoom and levels of detail.** Zoom, pan and a card's own size are three separate
things: a card's size is its reference size in world cells (changed only by resizing
it), zoom is one factor (`Viewport.Zoom`) applied to every position and reference size,
pan is the world point at the canvas's corner (`Viewport.Position`). Every zoom is
computed from the reference sizes, never from the previous zoomed size, so zooming in
and out cannot drift. None of it reaches a window: zooming, panning, moving and resizing
only redraw.

A new card has the grid's width and the shape of the map's own terminal, which is the shape
of your screen: a window you enter fills your client, so a card of that shape leaves no wasted
space when you position over it. Terminal cells are about twice as tall as wide, but card and
terminal are both counted in cells, so a terminal of W×H cells gets a card of w×h cells with
h = w×H/W (within the grid's row height, at least 6 rows). The window's own size, as tmux reports
it, does not matter (a detached 80×24 window still gets your screen's shape). Until the map has
its terminal size, a card takes its window's shape instead. Only new cards are sized this way:
saved cards and cards you resized keep their sizes. No window is resized.
Resizing a card by its corner changes only the card.

- Zoom steps: 10 15 20 25 33 40 50 60 75 **100** 125 150 200 250 300 400 600 800 %.
  A wheel notch climbs one step about the pointer; `−`, `+` about the middle of the
  canvas; the readout resets to 100 %; `Fit` and `Fill` have no 100 % cap (below).
  Wheel events within 80 ms of a zoom step are dropped, so a trackpad flick does not
  race through the steps.
- **Fine zoom:** Shift + scroll zooms about the pointer by 3 % an event, between and
  across the steps, with no damping, so a trackpad gesture of a dozen events moves about
  one or two steps' worth. A plain notch, `−` or `+` then climbs to the next step from
  wherever the fine zoom stopped. (Probed on Bob's MacBook trackpad, 2026-11-25: a Shift
  two-finger scroll arrives as a vertical wheel with the Shift flag.)
- **Mid** (a card whose displayed content is under 44×14 cells, down to the far cutoff): the card's frame in its status colour, with the
  window's panes inside as boxes in proportion to the real layout (`window_layout`). Each box
  says what runs in the pane (`pane_current_command`), the repository and branch of its
  directory (read from `.git/HEAD`, cached for five seconds, no `git` process), its title
  when a program set one (a shell's default host-name title is left out), and a
  state mark. A program that publishes a **glance** (`@tw-glance-far`, a badge line, and
  `@tw-glance-mid`, a list; [glance.md](glance.md) is the guide) draws it in its own
  box, **in place of the lines the map draws for a pane with no glance**: the badge line heads the box,
  and the pane's title, repository and branch and command do not show, even beside a badge line with no
  list (with a list its `@tw-idle` line gives way too). The marker for the active pane, the state mark,
  the meters and the pane's report lines stay. A pane with no glance shows its title, then its command
  close under the header, and its repository and branch on the box's bottom row (the line a short box
  drops after its status text). Right after the title come the pane's meters, when its program set
  `@tw-meters` (below); then the pane's own report: the speaking pane's full text under a `◆`
  (see "One voice per window" below), the pane's note, its `@tw-idle` line, the command and, in a row
  the box would otherwise leave blank, its own `@tw_status_text` when the title bar does not carry
  it whole. A pane that set `@tw-widget` shows only what its program publishes
  (title, meters, status text, note, idle line): no repository, branch or command. A
  short box drops lines from the bottom, so the title and meters go last, and the status text and then the repository and branch first. Neighbouring boxes share the one rule between them, and the boxes at the window's edge
  use the card's own border for theirs (so the rules cost a cell between two boxes, not three, and none
  at the card's edge); a rule takes the colour of the pane that owns it (the active pane owns every rule it
  touches, else the box below or to the right of it) and joins its neighbours with tees and crosses
  (`┬ ┼ ┠`, and `┴ ├ ┤` where it meets the card's border). The active pane has heavy rules and a `▸`; a dead pane says `exited`
  with a 💀; every live pane takes the window's bell and activity (tmux reports those per
  window), and its own hook state: a pane's mark is the state its program reported on it, and a
  window-wide value reads the same on every pane. A box too small for
  a border (under 6 cells wide or 3 high, counting the rules it shares) becomes a block in the state's colour with the command on it. Floating
  panes (`new-pane`) draw over the tiled ones; a zoomed window's card says `· zoomed`
  (tmux's layout keeps the tiling while a pane is zoomed).
- **Far** (below 100 % when the displayed card would be under 20×6 cells): a rectangle in
  the status colour with the window's ID and name on a darker title row and the state mark
  at its right end. 20×6 is about the least that fits a pane label or two, and below it the
  labels cannot be read. Below the title row, the body shows the meters of every pane in
  the window, one a row (`wk █████████▎  93%`), in the program's order while they all fit
  and the most urgent first when there are more meters than rows (at or past the line,
  then unknown, then highest), and the label and percent alone when a row is too narrow
  for a bar. Above the meters, the window's one headline (see "One voice per window"): up to two
  rows of it, then its `@tw-idle` line dimmed when the headline is a wait or fail line and no pane
  is working. One meter row always stays when there are meters. Each pane that publishes a glance
  adds a **band** under them on the box's dark ground: its badge line, then the rows of its list
  as the card has room, the last ending in a dim `+N` for the rows not shown. A window whose speaking pane
  set `@tw-widget` draws its meters alone there, with no text headline. A card with no body row keeps its
  title row alone. A far card can still be selected and entered.
- **Near** (a card whose displayed content is at least 44×14 cells, at any zoom; `minNearW`,
  `minNearH` in `zoom.go`): with the palette's **Live near view** off (the default), exactly
  mid, scaled to the larger card: the same pane boxes, head lines, meters (wider, with their
  line marks) and state marks, with the map reading no pane content for it. (Bob, 2026-11-23: "the non-live view near view isn't
  useful"; the last-lines snippets `near-snippets` drew went with that.) With it on, each
  pane box keeps one head line (never a meter or the status text: the program's screen
  shows those) and shows its pane's screen under it in the program's own
  colours, anchored to the newest output (`live.go`): a pane whose window showed output in
  the last two seconds is captured about four times a second, any other when its window has
  output since the last capture, no pane more than once a second. The map is read-only
  there too: the live view adds no tmux client or window and changes no window's size. The
  captures and the agent detectors (below) are the only places the map reads pane content,
  and it is bounded: only visible near cards with the option on, and boxes with room (a head
  line and two screen rows), are captured, all due panes in one `tmux` process and a
  background command, and none while your client shows another window. The captured
  screens stay in each card's `Screens` (`snippet.go`), which the agent detectors read.
  A full-screen app can say which part of its screen a live box should show: it sets the
  pane option `@tw-focus` on its own pane to `x,y,w,h` (cells from the pane's top-left), for
  example `tmux set-option -p -t "$TMUX_PANE" @tw-focus 38,2,82,49`, and sets it again when
  its layout changes. While the pane is on the alternate screen, the box shows that
  rectangle from its top-left corner, cut to the box, or, for `x,y,w,h,1` (a transcript,
  newest at the bottom), its last rows that hold anything; a value that does not parse or
  does not fit the pane is ignored (`livefocus.go`). easyloom, easymoot and easyhog set it.
- **Meters: `@tw-meters`.** A program can have its card draw meters at every level
  (`meters.go`; format settled with Bob on 2026-11-25). It sets the pane option `@tw-meters`
  on its own pane (`-p`: a window option would read back on every pane, and the map draws
  a value repeated from an earlier pane of the window once) to entries separated by `;`, each `label:value[:line]`: `value` is a
  whole percent from 0 to 100, or `?` for unknown, and `line`, when given, is the percent
  where the program warns. It sets it again when a reading changes and unsets it on exit;
  outside tmux it does nothing:

  ```sh
  tmux set-option -p -t "$TMUX_PANE" @tw-meters '5h:4:76;wk:93:80'
  tmux set-option -p -u -t "$TMUX_PANE" @tw-meters   # on exit
  ```

  Each meter draws as label, bar and percent, the bar scaled to the room (`wk █████████▎  93%`).
  Unknown is an empty track with `?` for the percent (`5h ░░░░░░░░    ?`), so the row keeps its
  place while a reading fails. Where the bar has eight cells or more, a `│` marks the line,
  cut into the bar in reverse once the meter reaches it. A row too narrow for a bar
  shortens the label before it would cut the percent, and stays blank when even the
  percent does not fit. An entry that does not parse is skipped and
  the rest draw; a value with none that parses leaves the card as if it were unset. Labels
  have controls stripped and are cut to 8 cells; at most 8 meters of a pane are read.
  Far cards draw them in the body, mid boxes and near boxes with the live view off right
  after the title, and live boxes not at all (their screen shows the program's own). A dead
  pane's meters are left out. The map reads the option in the same `list-panes` call as
  everything else (no extra process, no capture). **A meter never changes a card's state
  or colour**: those stay with `@tw_status` (Bob, 2026-11-25: "keep the two separate"), so a
  program that wants a warning colour sets that too. In a pane box the bar's fill (only
  the fill and its line mark) takes a colour by where the meter stands against its line,
  so it reads at a glance (Bob, 2026-11-25: "I'd like some color in there"): green under
  three quarters of the line, amber from there, red at or past it, and one steel blue for a
  meter with no line; unknown stays the grey track. Each clears 4.5:1 on the box
  background. Far cards keep the card's own text colour on its status fill, where green or
  red would fight the state colour, and so do the smallest boxes, drawn as a block in
  the state's fill; cards behind another use quieter bands; and with no colour
  (`NO_COLOR`) the bars draw as before. ai-kit's `usage-watch --display` sets both
  `@tw-meters` and `@tw_status`. A value left behind by a program that was killed stays until the pane closes or
  someone unsets it.
- Selection survives zoom and pan; Focus can enter any selected window.

**Card status.** A card's border and title bar carry its status in colour; died, bell and the
hook states add a single emoji mark at the right of the title bar, and active and quiet carry
colour and shading alone. The states describe any program in any window; nothing in the
map names or depends on a particular program. The sidebar lists every window with its mark, and the bar
counts the windows in each state that has a mark, so a card panned out of view still shows up.
The palette and the reasoning for it are in `colours.md` in the stitch's directory.

| State | Border and title bar | When |
|---|---|---|
| died | red, 💀 | any pane of the window has exited (needs `remain-on-exit`, or the window simply closes) |
| wait, work, done, fail | magenta ⏳, blue 🔨, teal ✅, orange-red ❌ | a program in the window set `@tw_status` to that word (next section) |
| sleep | violet, 😴, the time left in the age slot | a program said it rests until a wake time (`hook sleep <until>`; see Harness hooks) |
| overdue | amber, ⏰ | a sleeper's wake time has passed and nothing new was reported |
| watching | quiet lavender-grey, 👀 | the window's latest report is a bare `done` (the Stop hook's, no note) and at least one of its workers shows work (below) |
| bell | yellow, 🔔 | the window rang the terminal bell (tmux's `window_bell_flag`) |
| quiet | grey, no mark | no output for `--silence` (default 30 s; `--silence 0` turns it off) |
| active | pale green, no mark | output since the window was last viewed |
| selected | double border `╔═╗`, `◆` before the ID, brighter than the rest | the card you clicked (no window has the keys) |
| not selected | thin border, dimmed while any window is selected | |

In a hook state's title bar any age and the program's own short text sit to the left of
the mark: `4m · run tests? ⏳`.

When several states hold, the first in that order sets the colour and label
(`Priority` in `internal/canvas/palette.go`): died, then a hook state, then
bell, quiet, active. Selecting changes only the border's shape, the marker and
brightness, so a selected card that rang the bell shows both. A card with no status is
dim; selected with none it takes white. Every colour, glyph, label and the priority order sit in
`internal/canvas/palette.go`; colours are lipgloss colour strings in easyloom's
notation. The marks are single code points with default emoji presentation (no variation
selector, no joiner: combined graphemes break in x/vt and tmux), two cells wide, each with
an ASCII stand-in beside it in `Marks`; `TW_MARKS=ascii` switches to those. Nothing depends on a particular terminal program: with 256 colours
or more the entries draw as written, with 16 each maps to its nearest ANSI
colour, with none the card has no colour at all, and the mark in the title bar,
the border's line weight and the marker still carry the marked states. Active and quiet
carry colour and shading alone (the ≡ menu used to name them in words; the sidebar does not). The terminal's
colour support comes from lipgloss's own detection of the map's stdout.

**Status from the program: `@tw_status`.** Any program, script or hook can say
what state its window is in by setting a tmux window option, one line, with no
dependency on the map:

```sh
tmux set -w -t "$TMUX_PANE" @tw_status wait            # wants input
tmux set -w -t "$TMUX_PANE" @tw_status work            # busy
tmux set -w -t "$TMUX_PANE" @tw_status done            # finished
tmux set -w -t "$TMUX_PANE" @tw_status fail            # failed
tmux set -w -t "$TMUX_PANE" @tw_status_text 'run tests?'  # optional short label
tmux set -w -u -t "$TMUX_PANE" @tw_status              # clear it (also -u @tw_status_text)
```

Illustrations, none of them special to the map:

```sh
# from a shell prompt, around a long command
tmux set -w -t "$TMUX_PANE" @tw_status work; make; \
  if [ $? -eq 0 ]; then tmux set -w -t "$TMUX_PANE" @tw_status done; \
  else tmux set -w -t "$TMUX_PANE" @tw_status fail; fi

# in a build script
trap 'tmux set -w -u -t "$TMUX_PANE" @tw_status' EXIT
tmux set -w -t "$TMUX_PANE" @tw_status work
./build.sh || tmux set -w -t "$TMUX_PANE" @tw_status fail

# in a hook an agent program runs when it needs you or stops
tmux set -w -t "$TMUX_PANE" @tw_status wait
```

The map reads the options in the same `list-panes -s` call as everything else
(no extra process), so a change shows within about a
second. What it does with them:

- **Values.** `wait`, `work`, `done`, `fail`; spaces around them and capital
  letters do not matter. Any other value is **ignored**: the card looks as if
  the option were unset. `tmux show -w -t "$TMUX_PANE" @tw_status` shows what a
  window holds.
- **Priority.** Dead panes lead, then waits from hooks or detectors, then
  remaining live hooks, detectors and activity states (see Harness hooks below).
  Stale work yields to detectors and the bell. Each state has its own colour
  and mark (`Looks` and `Marks` in `palette.go`).
- **Clearing belongs to the program.** The map never sets, rewrites or clears
  `@tw_status` or `@tw_status_text`, and selecting a card acknowledges only the
  bell. A program that exits without clearing leaves its last word on the card;
  `tmux set -w -u` clears it from anywhere.
- **Age.** The title bar adds report age once it passes a minute (`4m ⏳`,
  then hours and days). The hook command writes `@tw_status_at`, the setter's own time
  in Unix seconds, and the map reads the age from it. When there is none, a status ages
  from the map's first sight of it or of its change. When `@tw_status` or `@tw_status_text`
  changes and `@tw_status_at` does not (a direct `tmux set -w @tw_status work` over a
  timestamp an earlier setter left), the age runs from the moment the map saw the change,
  so the new status reads fresh. The map's first reading of a window takes the timestamp
  as it stands. Whether `@tw_status_at` belongs in the written contract is for `app-interface`
  to decide; until then this is what the map does with it.
- **Text.** The window's headline (`@tw_status_text`, else `@tw_note`) appears after the word
  (`WAIT 4m · run tests?`) on a mid card's title bar, as much of it as fits (the label takes at
  most half the bar; cut with `…` when at least eight cells of it fit, else only the age and the
  mark), and over up to two rows of a far card. The map keeps up to 120 cells and cuts where it
  draws. Where the bar cannot show it whole, each mid or near box that has a row to spare after its
  command says it too. Control characters, including tabs and newlines, become
  spaces before the map sees them. Text without a recognised `@tw_status` shows
  nothing.
- **Scope.** A window option follows the window, survives the map restarting and ends with the
  window, and every pane of the window reads it. A **pane** option (`tmux set -p`) is that
  pane's own and wins for it; `tireless-watcher hook` sets its report that way. Setting it on the
  session or globally (`set -g`) would colour every window that inherits it; use `-w` on the
  pane's window, or `-p` on the pane.

**One voice per window.** A window says one thing, on its far card and its mid card's title bar:
what it is **doing**, else what it is **ready** to do, else what it **did**. The speaking pane is
the live pane with the most pressing state (wait, fail, work, done), the newest report breaking a
tie, except that a `work` report whose own `@tw_status_at` is **15 minutes** old or more ranks below
`done`: a pane whose agent was killed or ran out of usage never reports again, and would otherwise
hold the window at 🔨 over its neighbours' ✅ (a working agent re-stamps at every tool call; a report with
no stamp cannot be aged). Stuck work still speaks when no pane is done, and the stale-work rule below judges it;
its status text (else its note) is the *doing* line when it is waiting, failing or working,
and the *did* line when it is done. A working pane with no text (what Claude's and Codex's bare
hooks send) keeps the headline as `<its command> working`. `@tw-idle` is a pane option for the
*ready* line: a program publishes its own idle line, with no state
(`tmux set -p -t "$TMUX_PANE" @tw-idle 'next: fix-flake +2 queued'`, drawn exactly as written: the map adds no label; the older `@tw-next` is retired and no longer read),
it outranks a *did* line, and it shows only while no pane is working (Bob, 2026-11-26). On a mid card the speaking pane's
box carries a `◆` and its full text when other panes say something else. A window-wide
value reads on every pane and picks no pane out, as it did before. The whole contract, with each
option's scope, format and limit and what the map ignores and writes, is in
[interface.md](interface.md); a test (`interface_test.go`) holds the parts it can. A program
that wants to draw a small view of itself in its own box (a badge line and a list) reads [glance.md](glance.md), whose examples a test runs.

The map reads state with one `tmux list-panes -s` per second for the whole
session (bell flag, last-output time, `pane_dead`, the hook options, note and timestamp), the same call that already
tracked window names, now with each pane's command, title, path and layout. It never
reads pane content only for the live near view and enabled detectors (see above), and sets
no `monitor-*` option on any window or session:
activity and silence come from `window_activity`, which tmux keeps regardless.
"Viewed" means what tmux means (the window shown in tmux itself) plus one rule of the
map's: a card counts as viewed while it is selected. Selecting a card also selects its
window in your session, which makes tmux clear its bell flag. A bell stays flagged until
viewed; a new ring after you looked raises it again. (Cards have no client of their own, so a
second ring while the first still stands cannot be told apart.)
`--silence 30s` goes on the binding's command: `bind m run-shell -b 'tireless-watcher --silence 30s'`.

Double-clicking a title or body, choosing a window by its sidebar row twice, and Focus all
select the source window and switch your client back to its source session, where
tmux sizes the window for your client as it always does. The map stays alive;
your binding returns to its saved camera and selection. Back to tmux shares this
handoff, and Quit also stops the map.

The launcher accepts explicit server path (or socket name), expected server
PID, session ID, invoking client name and client PID. It revalidates these
before activation; a detached or session-switched client causes cleanup.
One stable OS lock per server incarnation/session prevents duplicate maps.
Creation-time ownership markers allow the next launch to remove stale hosts, and
the `tw-view-*` sessions older builds left behind, after a crash, including with
`remain-on-exit` enabled. Cleanup removes exact owned session/window IDs and key tables.
The source session's options, window options and existing bindings are untouched.
Launching from another client reuses the same map and returns the previous
invoker to its source window; socket names and paths resolve to the same map.
It leaves lock files in place to preserve their inode across restarts.

**The window tree** (`@tw-parent`; Bob, 2026-11-26: "a coordinator spawns its orchestrators as
children, the orchestrators spawn their works and other windows as children, this nested
hierarchy is represented in the side bar"). Placement says *beside whom* a card goes; the tree says
*whose* a window is. A window declares its parent with the window option `@tw-parent`, the parent's
window ID: `tmux set -w -t "$w" @tw-parent "$(tmux display -p -t "$TMUX_PANE" '#{window_id}')"`.
A window has one parent, so families nest and never overlap, to any depth.

- **No `@tw-parent`?** A window that carries an `@tw-origin` chain (each window tagged with the one
  before it, as ai-kit's orchestrate skill tags a row) belongs to the **root of that chain**: its
  orchestrator. So today's rows nest with no change to the scripts that make them.
- **A window that declares its parent heads its own row.** The chain walk stops there: a window tagged
  `@tw-origin` with a `C`-made orchestrator belongs to the orchestrator, not to the window above it.
- **`@tw-parent` set to `none`** declares the window top-level whatever its `@tw-origin` chain says, and
  a chain that reaches it stops there. (Unsetting `@tw-parent` cannot do that: the window would fall back
  to its chain's root.) The sidebar's drop on the foot writes it.
- **An unusable parent** (not a window ID, the window itself, a window that has gone or one off the
  map) falls back the same way: to the chain's root, else to the top level. A loop (A under B under A)
  is broken, never followed: a loop of declared parents falls back to each member's chain root; where a
  declared parent's own chain leads back, the declared link stays and the chain-derived one goes. A bad
  option cannot hang the map.
- **Who reads the tree:** the sidebar (nested rows, ▾/▸ folds, rolled-up counts), watching (a window's
  state includes everything under it) and title shortening (a name drops its parent's name). Placement
  still reads `@tw-origin` one step.
- **`c` and `C`.** `c` makes a top-level window; `C` makes a child of the selected window and sets
  `@tw-parent` on it. The map also writes it when a sidebar row is dropped on another row or the foot
  (see the sidebar). Dragging a parent's card moves that card alone.
- The tree lives in tmux: the options survive a restart of the map, and a script can read or set them.

**Layouts and new windows.** Each source session keeps its own arrangement:
position, reference size, stacking order and membership for each window, plus
camera position and zoom. Selection and gestures are runtime
state. Saves happen at completed gestures (including lost-release recovery),
after a wheel burst settles, on membership/name/index changes and on exit;
identical snapshots cause no filesystem write.

The state directory defaults to `$XDG_STATE_HOME/tireless-watcher` when
`XDG_STATE_HOME` is absolute, otherwise `~/.local/state/tireless-watcher`.
`--state /absolute/directory` overrides it for both layouts and locks. Each
layout lives at `layouts/<key>/layout.json` beneath it: `<key>` is the full
SHA-256 of the canonical tmux socket path, a NUL byte, and the literal source
session name. Socket name/path aliases share it; different sessions and sockets
keep separate layouts. Recreating a session with the same name at the same
socket restores its layout after a server restart. Renaming the session or
changing sockets starts a separate arrangement.

JSON format **version 1** has `version`, `cards` (true, written by the card map), `camera` (`position`, `zoom`) and
`windows`, a map from literal window names to arrays of records (`index`,
`geometry` with world `position` and `reference` size, `z`, optional `off_map`).
Names are case-sensitive, with spaces and punctuation preserved exactly as
tmux stores them. Duplicate names match in ascending saved window-index order
to the current same-name windows in ascending index order. Runtime window IDs
keep a rename attached to the same layout while the map runs; the next save
adopts the new name. Renames made while the map is stopped are new names.
Absent windows retain records for a later same-name return, and the map forgets a record
once no window has carried its name for 30 days (Bob, 2026-11-26, decision 33): each record
carries `"seen"`, the day a window last bore the name, and a file from before the stamp has its
records stamped when read, not dropped. There is no row to forget them by hand. Duplicates cannot
preserve a particular identity across a restart if their relative order changed.

The card map keeps format version 1, so an older build still reads what it saves
(an unknown version makes a build set the file aside and start fresh). A file from the
live-tile build has no `cards` field; it loads as it is, its positions, sizes, stacking,
membership and camera arranging the cards, and the first save copies it once to
`layout.pre-cards-<unix time>.json` beside it before writing the marked file. A missing file starts a fresh grid. Malformed, oversized (over 8 MiB), or
unsupported-version files are preserved as `layout-invalid-*.json` beside the
layout and a fresh arrangement starts; invalid individual entries are skipped
and invalid cameras reset. If the original cannot be backed up or read, it is
left in place and saving is blocked. Warnings appear at the sidebar's foot and the palette's; exit also
reports a save failure. Files are written with mode 0600 through a temporary
file, file sync, atomic rename and directory sync. New directories use 0700.

New source-session windows land on the map automatically, as cards of the window's
shape. Where a new card goes to the right of is the first of these that applies
(each reads what tmux already reports; none is process ancestry):

1. **`@tw-origin`**, a window option naming the window ID it came from (placement reads
   it one step; the tree below reads the whole chain). Any script
   can set it, and it works for batches too. From a script running in a tmux pane:
   `w=$(tmux new-window -d -P -F '#{window_id}' 'cmd') && tmux set -w -t "$w" @tw-origin "$(tmux display -p -t "$TMUX_PANE" '#{window_id}')"`
   A value that is not a window ID on the map is ignored. A window that appears
   while the map runs and carries a usable tag takes its place beside its origin
   even when the layout file holds a saved place for its name (an earlier window of
   that name, now gone); that saved place is spent. An untagged window still takes
   its saved place. The map reads once a
   second, so it can see the window a moment before the tag; a card the map placed
   itself, or restored from its saved place, less than three seconds earlier, and
   that you have not moved or resized, moves beside its origin when the tag shows. To tag in the same tmux command line
   as the creation (an appended window only): `s=$(tmux display -p -t "$TMUX_PANE" '#{session_id}')`
   then `tmux new-window -d -t "$s:" 'cmd' \; set -w -t "$s:\$" @tw-origin "$o"`,
   with `$o` the origin's window ID (`s:$` names the session's last window).
2. **Inserted mid-list.** `tmux new-window -a -t X` puts the window right after X in
   index order, so a single new window that is not last by index takes the window
   just before it.
3. **The window Bob came from.** A single new window that became active (prefix-c)
   takes tmux's last window.
4. **The session's active window**, as the map last read it, for a single detached
   window.

Rules 2 to 4 apply to one new window only; an untagged batch is ambiguous. Collisions
shift the card down to a free position. Ambiguous batches and missing/removed parents
use a free lane to the right of the arrangement, marked `new ·` until selected or
moved during that run. Set `TW_NEW_WINDOW_PLACEMENT=free` to always use that marked
lane. A new window may land beyond the current viewport; Fit brings it into view, or
Focus enters it natively.
No hooks or options are installed on the source session or server.

This is the optional binding; no configuration is installed automatically.
The test fixtures use private servers only.

```tmux
bind m run-shell -b 'tireless-watcher'
```

Stock tmux binds `prefix m` to `select-pane -m` (mark the pane); this line replaces
that binding. Choose another key if you use marked panes. To put the stock binding back on a
running server: `tmux bind m select-pane -m` (`tmux unbind m` would leave `m` bound to nothing).

The explicit `launch --server PATH --server-pid PID --session '$ID' --client TTY
--client-pid PID --state DIRECTORY` form remains available for fixtures.

No command the map runs changes any window's size: tests record every window's size,
pane IDs and PIDs before, during and after the gestures and compare them
(`TestMapNeverResizesAnyWindow`). No product code sets sizing options; a window keeps
the size tmux gave it from your client. Combined graphemes can break in ordinary tmux and
in the `x/vt` embedding the live-tile experiment used (removed from the tree; the evidence stays in
the loom); Bob accepted this known limit at the 2026-11-21 tour.

**Cost** (measured 2026-11-25 on Bob's Mac, macOS, tmux 3.7b, at machine load 2.7–3.8; `map-cost`). The figures are % of one core over 30 s, after subtracting start-up. They cover 7, 15 and 20 cards, a third of them streaming output:
- **On the map, idle:** about 1 % for the map and under 1 % for the tmux server.
- **Away in plain tmux:** about 0.5 %.
- **Zooming:** 4–5 %.
- **Panning:** about 2 % with part of the map on screen, and 11–13 % map plus 8–10 % tmux server with every card on screen (fitted, or seven cards).
- **Live near view on (15 cards):** idle 3.8 %.
- **Agent detectors** add 0.6–1.7 %.

Memory: the map's peak is about 15 MB, rising to 28–40 MB once zoomed in (card caches are kept until redrawn smaller), and the tmux server stays under 5 MB. To measure again: `TW_MEASURE_CARDS=1 go test -count=1 -run TestMeasureCardCPU -v ./internal/canvas` (without `-race`); the test's comment lists the variants.


## Scripting the map

Two commands let a script see and move cards. Run them from a pane on the tmux server
the map is on (they read `$TMUX`, and `cards` also `$TMUX_PANE`). Neither touches a
window's size.

`tireless-watcher cards [--json]` lists the cards of the running map for the session
the command runs in, as the map holds them now (not as `layout.json` last saved them).
One line per card, the name last because it may hold spaces:

```
@3 x=61 y=1 w=57 h=21 zoom=1 mid build
@5 x=1 y=30 w=57 h=17 zoom=1 mid off-map notes
```

`x`, `y`, `w` and `h` are the card's place and size in world cells, as in `layout.json`
(`w` and `h` are its size at 100% zoom). `zoom` is the camera's zoom. The next word is
the detail the card draws at that zoom: `far`, `mid` or `near` (`near` shows only
while the palette's live near view is on; with it off a near-sized card draws `mid`).
`off-map` marks a card Bob moved off the map. `--json` prints one object:
`{"version", "pid", "zoom", "cards": [{"id", "name", "x", "y", "width", "height",
"zoom", "detail", "offMap"}]}`. The running map writes `cards.json` beside
`layout.json` (atomically, whenever a card or the camera changes, not while a card is
being dragged) and removes it when it stops. With no map running (no file, or its
writer's pid gone) `cards` prints `no map is running for this session` on stderr and
exits 1.

`tireless-watcher place <window> --right-of|--left-of|--above|--below <origin> [--step right|left|up|down]`
asks the map to put the card of `<window>` on that side of the card of `<origin>`. Both
are window IDs (`@3`); the command sets the window option `@tw-place` to
`<side>:<origin>` on `<window>` (`right-of:@1`, `below:@1`; with a `--step` other than the
side's own, `below:@1/down`) and exits 0 (1 for a usage error, either not a window ID, or
a window that does not exist). Flags may come first, and take their value after a space
or an `=`. The map reads the option in its once-a-second read and places the card 4
cells from the origin's card, keeping the card's own size:

| Side | Where | When that spot is taken |
|---|---|---|
| `--right-of` | to its right, level with its top (where a new `@tw-origin` window goes) | steps down |
| `--left-of` | to its left, level with its top | steps down |
| `--below` | under it, level with its left edge | steps right, so cards line up in a row under it |
| `--above` | over it, level with its left edge (the card's bottom 4 cells above the origin's top) | steps right |

`--step` names another way to step (`right`, `left`, `up` or `down`), by the card's own
width or height plus the gap until it overlaps no card. Left and above may land at
negative world cells; the layout keeps them. The map then saves and unsets the option.
A request the map cannot apply (an origin that is not on the map, or a value it does not
read) is cleared without moving anything. Moves Bob makes afterwards stand. With no map
running the option waits, and the next map applies it. A script sees the move in
`cards` a second or so later.

```sh
w=$(tmux new-window -d -P -F '#{window_id}' 'cmd')
tireless-watcher place "$w" --right-of "$(tmux display -p -t "$TMUX_PANE" '#{window_id}')"
v=$(tmux new-window -d -P -F '#{window_id}' 'cmd')
tireless-watcher place "$v" --below "$w"     # under $w; a second one steps right along the row
sleep 2; tireless-watcher cards | grep -e "^$w " -e "^$v "
```

## Harness hooks

`tireless-watcher hook wait|work|done|fail [note]` (and `hook sleep <until> [note]`, below) silently reports on the pane
`$TMUX_PANE` (its own options, not the window's, so several agents in one window each keep a
report and the window speaks for the most pressing one), using the server in `$TMUX`. It does nothing outside tmux,
exits successfully even on errors, and bounds its one tmux process to one second.
Omitting the note clears the previous note, with one exception: a bare `done`
(what a harness's Stop hook sends at every turn's end) leaves a `wait`, `done` or
`fail` that carries a note, because an agent reported it itself in that turn
(`hook wait 'CHECK SLOT'`). The next turn's bare `work` clears it.
The note goes to `@tw_note` (shown under each pane title at mid and near), not to
`@tw_status_text`: `hook` never writes the status text, which only a direct setter
sets. With no status text, the note is the window's headline, which the far card's body and
the mid title bar carry.
`tireless-watcher hook clear` removes the pane's status, note, timestamp and wake time. Both a report
and `clear` also unset the window's own `@tw_status`, `@tw_status_text`, `@tw_note`, `@tw_status_at`
and `@tw_wake` in the same tmux call: before this release `hook` wrote the window's options, and
a window-level report it left (an old `work`, a noted `wait`) would otherwise read back for ever on
every pane that runs no hook, an easyloom pane beside the agent, say, and outrank the agent's
own `done`. A window whose window-level report another program owns (`usage-watch` sets them with
`-w` on its own window and rewrites them each reading) loses them until that program's next
reading if a hook runs in one of its panes: give such a program a window of its own. Setters own
clearing their reports. After installing a new build, restart the map: an old map reads only each
window's first pane.
The bare-done rule above holds per pane: one pane's bare `done` leaves that pane's noted
report, and never touches another pane's.

**😴 Sleeping.** `tireless-watcher hook sleep <until> [note]` says the pane's program rests until a
time (Bob, 2026-11-27: "it would be great if in this instance, the coordinator agent pane made it
clear it was sleeping and when it would wake up"). `<until>` is a local clock time (`15:20`, `3:20pm`),
a duration with a unit (`25m`, `1h30m`), an RFC 3339 time or Unix seconds (ten digits or more); one the
hook cannot read, or more than a year ahead, sets nothing. It sets `@tw_status sleep` and `@tw_wake` (Unix seconds) with the note and stamp. The card
takes **😴** (`Z` with `TW_MARKS=ascii`; 💤 stays with the detected idle agent), the time left in the
age slot (`0:42`) and the headline `till 15:50 · <note>`, on the far card, the mid title bar and the
sidebar; the bar counts it as its own state, never as work. It ranks below work and above done.
It ends at the next `hook work` (a harness sends it at the first tool call or prompt after waking),
any other state, or `hook clear`; a bare `hook done` keeps it while the wake time is still ahead.
When the wake time passes with nothing new, the card reads **⏰ overdue** (`o`): `+4m · since 15:50`
on the title bar, `+4m overdue` over `since 15:50 · …` on a far card. The countdown is worked out from the stored wake time at each redraw, once a minute, with no
extra tmux call. To sleep, send `tireless-watcher hook sleep <until> [note]` as the turn's **last tool
call** and end the turn: `PreToolUse` sends `hook work` before every tool call, so a later call would clear
the sleep, and a foreground `sleep` in a tool call is capped at minutes (blocked outright in Claude Code).
The Stop hook's bare `done` at the turn's end keeps the sleep while its wake time is ahead, and the woken
session's first `hook work` clears it. What wakes the session is outside the map (a scheduled wake-up, a
groundhog item, Bob).
The whole contract is in [interface.md](interface.md), "Sleeping".

`--print-hooks claude` prints settings entries for Claude Code; `--print-hooks codex`
prints native TOML hooks and a legacy `notify` alternative. Each includes removal instructions. These commands
only print: merge the entries yourself, preserving existing hooks/notifiers.
No harness configuration is read or changed. Each printed command is guarded,
`command -v tireless-watcher >/dev/null && tireless-watcher hook … || true`, so a harness
whose config still names the hook after the binary has gone runs a quiet no-op that exits 0
rather than failing at every event. The legacy `notify` array runs no shell, so it has no guard:
remove it with the binary.

As checked against the harness docs on 2026-11-22: Claude's UserPromptSubmit and
PreToolUse report work, Stop reports done, and Notification reports wait for
permission/input types. `notification_type=permission_prompt` distinguishes a
permission prompt from `idle_prompt` (ignored); a permission notification can
arrive about six seconds after the prompt. Codex's external `notify` emits agent-turn-complete, accepted by the JSON adapter
for done. A real 0.169.0 test emitted that event before an approval prompt as well
as after the final response, so the printed recommendation uses native
UserPromptSubmit/PreToolUse for work, PermissionRequest for wait and Stop for done.
The printed notify block remains a **legacy alternative**, used instead of the
native entries. Review and trust native commands in Codex's `/hooks` browser;
hooks awaiting review are skipped. With notify alone, use detectors for work/wait
and clear/replace the previous done at a new turn. These snippets do not report
crashes or usage stops; PermissionRequest does not cover every input dialog.
[Claude hook reference](https://code.claude.com/docs/en/hooks),
[Codex notifications](https://developers.openai.com/codex/config-advanced/),
[Codex lifecycle hooks](https://developers.openai.com/codex/hooks/).

The final precedence is: dead pane; hook wait or detected input/permission wait;
other hooks (overdue and sleep sit among them, just below work; watching, just above done); detected done/working; bell;
detected idle; stale work; quiet/activity.

A detected wait outranks a hook's work, done or fail, on its own pane and in the
card roll-up. A work report at least **five minutes** old becomes **⌛ stale work**
(`s` with `TW_MARKS=ascii`) when detectors read idle/done with no working pane, or
its window has produced no output for five minutes. A frozen cached spinner
cannot keep a quiet report live. This uses the existing detector results and
activity read; it adds no capture. A fresh `hook work` refreshes `@tw_status_at`,
including repeated work reports; old manual setters without a timestamp age from
first observation. The map only changes the displayed state, never the report.

**👀 Watching.** A harness's Stop hook sends a bare `hook done` at every turn's end, so an
orchestrator that ended its turn to wait on its workers would read ✅ done. When a window's
latest report is such a bare `done` (no note) and at least one window **under it in the window tree**
(its children, their children, and so on) shows work, the card reads **watching** instead: 👀 (`w` with
`TW_MARKS=ascii`) on a quiet lavender-grey border, with no age or text. A window shows work when it has a
hook `work` report (not stale) or a detector reads it working. So an orchestrator whose row of windows
chains `@tw-origin` (each tagged with the one before it) reads watching while the last of them works, and a
finished worker in the middle of the row does not: it has nothing under it. A noted
`hook done <note>`, a bare done with no working worker, and every other state look as before.
The rule reads statuses the map already holds each second; when the last worker stops
working, the card reads done again without a new hook.

`@tw_note` is an independent short line below each pane title on mid and near
cards (a window-wide note repeats on its panes). When a state's report has no status
text, its note is the window's headline and reaches the far card and the title bar too. Notes have controls stripped, whitespace squeezed and are capped at
80 cells; a box drops repository/command lines before the note. Direct setters
may set or clear `@tw_note` in the same way as `@tw_status`.

## Uninstalling

`tireless-watcher uninstall [--dry-run] [--state DIR] [--socket NAME | --server PATH]`
(`-L`/`-S` work too) removes what the tool made, and prints what only you can remove.
`--dry-run` lists both and removes nothing.

- **On one tmux server**, the one in `$TMUX` (or the one named, or tmux's default socket
  outside tmux): every host session the tool left (a map killed under `remain-on-exit on`,
  a launch that died half way), with its key table, and every host key table whose session
  has gone. Each is matched by the marker it was created with and its exact ID, never by a
  name: a session is the tool's only when its `TW_MAP_HOST` record holds up against this
  server's PID, or (with no record) its `TW_MAP_SCOPE` marker is a scope this server could
  have made; a lone table only when it is named `tw-map-<24 hex>`, no session of that name
  is live, and it binds exactly `Any send-keys`. A session or table that only looks like
  one of these is left alone. On another server, run it again with `--socket`/`--server`.
- **In the state directory** (`~/.local/state/tireless-watcher/`, `$XDG_STATE_HOME`'s, or
  `--state`'s), only what has the shape the tool gives it: the scope locks
  (`<24 hex>.lock`), each layout directory (`layouts/<64 hex>/`) that holds only the map's
  own files (`layout.json`, `cards.json`, and its `layout.pre-cards-*.json` and
  `layout-invalid-*.json` backups), and the glance files (`glance/<server PID>/%<pane>`,
  and a `%<pane>.tmp` a writer left). Then each of those directories that is left empty,
  then the state directory itself if it is left empty. Anything else there, look-alikes
  included (`layouts/notes/`, a layout directory holding a file of yours), is kept and
  named, so a `--state` that names one of your own directories loses nothing of yours.
  It reports only removals it made: a second run says nothing of the tool's was there.
- It **refuses**, removing nothing, while a map runs on that server (quit it: `>`, then
  `q`, then Enter) or while another process holds a lock in the state directory (a map on
  another server, or a launch in progress). If tmux does not answer in time it stops with
  nothing more removed and says to try again: a timeout says nothing about what is there.
- Then it **prints** the binary's path, the binding line (`--print-binding`'s) and the
  harness hook entries (Claude Code's and Codex's), with the files each usually lives in,
  naming those that mention `tireless-watcher`. It reads those files and changes none.
