package canvas

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/zealtv/tireless-watcher/internal/tmux"
)

// How the map learns that Bob is back (2026-11-22, from the mid-stitch review).
//
// While his client shows another window the map does not poll. The host session
// carries a hook that signals a tmux wait channel when a client arrives
// (client-session-changed fires for the session the client switches to, so only
// the tool-owned host session needs the hook), and the map keeps one blocking
// `tmux wait-for` child on that channel. The child costs nothing while it waits; when
// the hook signals it, it exits, the map hears of it as a wakeMsg and reads tmux at
// once, and a new child waits again. Measured on a private socket (tmux 3.7b): the
// waiter woke 17 ms after switch-client, and a signal sent while nobody waits is
// kept for the next waiter, so no arrival is lost between two waits.
//
// A slow safety reconcile (awayProbe) remains for a detach or a vanished server.

// wakeChannel names the channel for one map instance.
func wakeChannel(instance string) string { return "tw-map-wake-" + instance }

// wakeMsg says a client has arrived on the host session.
type wakeMsg struct{}

// installWakeHook makes the host session signal the map's channel when a client
// switches to it. The hook is an option of the tool-owned session and goes with it.
func installWakeHook(server tmux.Server, hostSession, instance string) error {
	_, e := server.Run("set-hook", "-t", hostSession, "client-session-changed", "wait-for -S "+wakeChannel(instance))
	return e
}

// signalWake signals a map's channel from outside: after handing a client to the
// host (so a map already waiting wakes even if the hook could not fire), and when
// cleaning up a crashed map (so its orphaned waiter exits).
func signalWake(server tmux.Server, instance string) {
	_, _ = server.Run("wait-for", "-S", wakeChannel(instance))
}

// wakeLoop keeps one waiter on the channel until ctx ends, sending a wakeMsg each
// time it is signalled. A failing tmux (the server gone) is retried slowly: the
// safety reconcile decides what that means.
func wakeLoop(ctx context.Context, server tmux.Server, instance string, send func(tea.Msg)) {
	server.ExpectedPID = ""
	for ctx.Err() == nil {
		if err := server.Command(ctx, "wait-for", wakeChannel(instance)).Run(); err != nil {
			if ctx.Err() != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
			continue
		}
		send(wakeMsg{})
	}
}
