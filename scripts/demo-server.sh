#!/bin/sh
# Stage a demo tmux server (socket "twdemo") with neutral windows, for the README's screenshot.
# Never touches your own tmux server. Usage:
#   scripts/demo-server.sh up      build, start the server, publish states, open the map in window "map"
#   scripts/demo-server.sh down    kill the demo server and remove its scratch directory
# Then attach with: tmux -L twdemo attach   (or capture: scripts/demo-capture.py)
# Set COLS and ROWS to change the size (default 150x44).
set -eu
cd "$(dirname "$0")/.."
SOCK=twdemo
T="tmux -L $SOCK"
D=${TW_DEMO_DIR:-${TMPDIR:-/tmp}/twdemo}

case "${1:-up}" in
down)
	$T kill-server 2>/dev/null || true
	rm -rf "${D:?}"
	exit 0
	;;
up) ;;
*) echo "usage: $0 up|down" >&2; exit 2 ;;
esac

$T kill-server 2>/dev/null || true
rm -rf "${D:?}"
mkdir -p "$D/work" "$D/state"
go build -o "$D/tireless-watcher" ./cmd/tireless-watcher
BIN="$D/tireless-watcher"
export XDG_STATE_HOME="$D/state"

# Neutral directories, so no pane title or path shows a real one.
for n in api web docs coordinator tests home; do mkdir -p "$D/work/$n"; done
W="$D/work"

$T -f /dev/null new-session -d -s demo -n coordinator -x "${COLS:-150}" -y "${ROWS:-44}" -c "$W/coordinator" "PS1='\$ ' exec sh"
$T set -g default-command "PS1='\$ ' exec sh"
$T set -g allow-set-title off
$T set -g mouse on
$T set -g status off
$T set -g history-limit 2000
for spec in api web docs "worker-1" "worker-2" tests; do
	dir=$spec; case $spec in worker-*) dir=api ;; esac
	$T new-window -d -t demo -n "$spec" -c "$W/$dir"
done
$T split-window -d -h -t demo:tests -c "$W/tests"
$T split-window -d -h -t demo:api -c "$W/api"
$T split-window -d -v -t demo:web -c "$W/web"

pane() { $T display -p -t "demo:$1.${2:-0}" '#{pane_id}'; }
win() { $T display -p -t "demo:$1" '#{window_id}'; }
# Run `tireless-watcher hook` as if from that pane.
hook() { # pane state [note]
	p=$1; shift
	TMUX="$($T display -p '#{socket_path},#{pid},0')" TMUX_PANE=$p "$BIN" hook "$@"
}
say() { $T send-keys -t "$1" "$2" Enter; }

say "$(pane coordinator)" "clear; echo 'v0.4 run: 3 stitches out'"
say "$(pane api 0)" "clear; echo 'go test ./...'; echo 'ok  api/server  0.8s'"
say "$(pane api 1)" "clear; echo 'tail -f api.log'"
say "$(pane web 0)" "clear; echo 'npm run dev'"
say "$(pane docs)" "clear; echo 'docs: writing the install guide'"
say "$(pane tests 0)" "clear; echo 'go test -race ./...'"

title() { $T select-pane -T "$2" -t "$1"; }
title "$(pane coordinator)" "coordinator"
title "$(pane api 0)" "api server"
title "$(pane api 1)" "api log"
title "$(pane web 0)" "web dev server"
title "$(pane web 1)" "shell"
title "$(pane docs)" "docs"
title "$(pane worker-1)" "worker 1"
title "$(pane worker-2)" "worker 2"
title "$(pane tests 0)" "go test"
title "$(pane tests 1)" "shell"

hook "$(pane coordinator)" work 'directing three workers'
hook "$(pane worker-1)" work 'adding the export command'
hook "$(pane worker-2)" wait 'which date format do you want?'
hook "$(pane api 0)" done 'tests pass'
hook "$(pane tests 0)" fail '2 tests failed: TestExport, TestLogin'
hook "$(pane docs)" sleep "$(( $(date +%s) + 5400 ))" 'back after the review'

# Notes (what is ready to do next), a glance or two, and a small tree.
$T set-option -p -t "$(pane web 0)" @tw-idle 'next: wire up the settings page'
$T set-option -p -t "$(pane tests 0)" @tw-glance-far ':suites;ok:● 41;bad:✗ 2'
$T set-option -p -t "$(pane tests 0)" @tw-glance-mid 'ok:● api;ok:● web;bad:✗ export;bad:✗ login;quiet:○ e2e'
$T set-option -p -t "$(pane coordinator)" @tw-glance-far ':stitches;busy:◐ 2;ok:● 1'
$T set-option -p -t "$(pane coordinator)" @tw-glance-mid 'busy:◐ export-command;busy:◐ login-fix;ok:● readme'
CO=$(win coordinator)
for w in worker-1 worker-2 api; do $T set-option -w -t "demo:$w" @tw-parent "$CO"; done
for w in coordinator web docs tests; do $T set-option -w -t "demo:$w" @tw-parent none; done

# A plain window to run the map from (scripts/demo-capture.py does it, in a pty client).
$T new-window -d -t demo -n shell -c "$W/home"
echo "demo up: tmux -L $SOCK attach -t demo   (window to run the map from: demo:shell)"
