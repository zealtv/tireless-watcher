package canvas

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/zealtv/tireless-watcher/internal/tmux"
)

// hostRecord is installed atomically in the session environment at creation.
// Source/Scope/Instance establish ownership; the remaining fields identify the
// current invoking client and its return destination. A launcher may hand a live
// map to another client by replacing this one record, never by guessing a name.
type hostRecord struct {
	Source, Scope, Instance   string
	Client, ClientPID, Origin string
}

func (r hostRecord) value() string { b, _ := json.Marshal(r); return string(b) }
func (r hostRecord) table() string { return "tw-map-" + r.Instance }
func (c Context) readHost(session string) (hostRecord, error) {
	// One tmux run for everything the map reads about its host each second.
	env, e := c.Server.Run("show-environment", "-t", session)
	if e != nil {
		return hostRecord{}, e
	}
	return c.parseHost(env)
}

// parseHost reads and validates the host record from `show-environment` output.
func (c Context) parseHost(env string) (hostRecord, error) {
	var r hostRecord
	var v, scopeMarker string
	for _, line := range strings.Split(env, "\n") {
		switch {
		case strings.HasPrefix(line, "TW_MAP_HOST="):
			v = line
		case strings.HasPrefix(line, "TW_MAP_SCOPE="):
			scopeMarker = line
		}
	}
	if v == "" {
		return r, fmt.Errorf("missing host marker")
	}
	if e := json.Unmarshal([]byte(strings.TrimPrefix(v, "TW_MAP_HOST=")), &r); e != nil {
		return r, e
	}
	source := c
	source.Session = r.Source
	token, err := hex.DecodeString(r.Instance)
	if !id(r.Source, '$') || !id(r.Origin, '@') || err != nil || len(token) != 12 || r.Scope != source.scope() || r.Client == "" || r.ClientPID == "" {
		return r, fmt.Errorf("invalid host ownership record")
	}
	if scopeMarker != "TW_MAP_SCOPE="+r.Scope {
		return r, fmt.Errorf("host scope mismatch")
	}
	return r, nil
}

// launchSource also handles a binding expanded while the client is already in
// an owned host session. Scope always refers to the original source session.
func (c Context) launchSource() (Context, string, error) {
	if r, e := c.readHost(c.Session); e == nil {
		sid, _, e := c.clientLocation()
		if e != nil || sid != c.Session {
			return c, "", fmt.Errorf("invoking client left host session")
		}
		c.Session = r.Source
	}
	current, e := c.Validate()
	if e != nil {
		return c, "", e
	}
	sid, _, e := c.clientLocation()
	if e != nil {
		return c, "", e
	}
	if sid != c.Session {
		r, e := c.readHost(sid)
		return c, r.Origin, e
	}
	return c, current, nil
}

func (c Context) returnClient(session string, r hostRecord) (bool, error) {
	return c.returnClientTo(session, r, "")
}

// returnClientTo shares Back's attachment validation. Explicit entry destinations
// must still exist; only a plain Back may fall back when its origin has gone. A
// timeout comes back as an error wrapping tmux.ErrTimeout (tmux did not answer, so
// nothing is known: try again); a client that has gone or moved away is (false, nil).
func (c Context) returnClientTo(session string, r hostRecord, destination string) (bool, error) {
	c.Client, c.ClientPID = r.Client, r.ClientPID
	sid, _, e := c.clientLocation()
	if errors.Is(e, tmux.ErrTimeout) {
		return false, e // tmux did not answer: not "detached, replaced, or moved away"
	}
	if e != nil || sid != session {
		return false, nil
	} // detached, replaced, or moved away
	if destination == "" {
		windows, e := c.windows()
		if e != nil {
			return false, e
		}
		for _, w := range windows {
			if destination == "" || w.ID == r.Origin {
				destination = w.ID
			}
			if w.ID == r.Origin {
				break
			}
		}
		if destination == "" {
			return false, fmt.Errorf("source session has no return window")
		}
	}
	e = c.handoff(destination)
	return e == nil, e
}

// untilAnswered runs f, and again while it times out, up to maxReadFailures tries
// (as long as the map itself would ride out a stall). It returns the last error: nil,
// an answer from tmux, or the final timeout. A timeout is tmux not answering, never
// "the host is gone" or "the client moved away" (reviewer L3, 2026-11-26).
func untilAnswered(f func() error) error {
	var e error
	for try := 1; try <= maxReadFailures; try++ {
		if e = f(); !errors.Is(e, tmux.ErrTimeout) {
			break
		}
	}
	return e
}

// readHostPatiently is readHost, tried again while tmux times out.
func (c Context) readHostPatiently(session string) (r hostRecord, e error) {
	e = untilAnswered(func() (err error) { r, err = c.readHost(session); return })
	return
}

// returnClientPatiently is returnClient, tried again while tmux times out. A
// switch-client that timed out stays in tmux's socket and runs when tmux wakes, so a
// try after a timeout may find the client already on the source session: that is
// the return having happened, not the client having moved away (reviewer L1,
// 2026-11-27).
func (c Context) returnClientPatiently(session string, r hostRecord) (returned bool, e error) {
	timedOut := false
	e = untilAnswered(func() error {
		var err error
		returned, err = c.returnClient(session, r)
		if err == nil && !returned && timedOut {
			where := c
			where.Client, where.ClientPID = r.Client, r.ClientPID
			sid, _, le := where.clientLocation()
			if errors.Is(le, tmux.ErrTimeout) {
				err = le
			} else if le == nil && sid == r.Source {
				returned = true
			}
		}
		if errors.Is(err, tmux.ErrTimeout) {
			timedOut = true
		}
		return err
	})
	return
}

// removeHost checks the current creation marker, removes only this instance's
// table, then its exact session ID. This order leaves a recovery marker if the
// process crashes between the two operations.
func (c Context) removeHost(session string, expected hostRecord) error {
	r, e := c.readHost(session)
	if e != nil {
		return e
	}
	if r.Scope != expected.Scope || r.Instance != expected.Instance {
		return fmt.Errorf("host ownership changed")
	}
	if _, e = c.Server.Run("unbind-key", "-q", "-a", "-T", r.table()); e != nil {
		return e
	}
	_, e = c.Server.Run("kill-session", "-t", session)
	return e
}

type liveHost struct {
	Session, Window string
	Record          hostRecord
}

func (c Context) activateHost(h liveHost, origin string) error {
	if _, e := c.Validate(); e != nil {
		return e
	}
	r := h.Record
	if r.Client != c.Client || r.ClientPID != c.ClientPID {
		if _, e := c.returnClient(h.Session, r); e != nil {
			return e
		}
	}
	if r.Client != c.Client || r.ClientPID != c.ClientPID || r.Origin != origin {
		r.Client, r.ClientPID, r.Origin = c.Client, c.ClientPID, origin
		if _, e := c.Server.Run("set-environment", "-t", h.Session, "TW_MAP_HOST", r.value()); e != nil {
			return e
		}
	}
	if _, e := c.Validate(); e != nil {
		return e
	}
	_, e := c.Server.Run("switch-client", "-c", c.Client, "-t", h.Session+":"+h.Window)
	if e == nil {
		signalWake(c.Server, r.Instance) // the hook signals too; this covers a client already there
	}
	return e
}

// rescue is what runs in the host pane after `serve` has ended (launch.go builds the
// pane's command as `serve; rescue`). A map that exits normally has already removed
// its host session, which ends the pane before this runs. One that was killed
// (kill -9, the OOM killer, a fatal runtime error) has not: the client still sits on
// the host pane, and what happens next would depend on Bob's config. With tmux's
// default detach-on-destroy the client would detach when the pane went; with
// remain-on-exit on it would stay on a dead pane with no prefix and a key table
// that sends every key to it (review M5). So the pane stays alive until this has
// returned the client to its window, and then removes the session and the key table
// as a normal quit does. It does nothing if the host has already gone or changed.
func rescue(c Context, hostSession, instance string) error {
	// A timeout is tmux not answering, not the host being gone: wait for it, as long
	// as the map itself would (the pane stays alive meanwhile), and give up only on
	// an answer that says the host is not ours or has gone (reviewer L3, 2026-11-26).
	r, e := c.readHostPatiently(hostSession)
	if e != nil || r.Instance != instance || r.Scope != c.scope() {
		return nil
	}
	signalWake(c.Server, instance) // the dead map's waiter exits
	// Known limit (reviewer L2, accepted by Bob 2026-11-27): after maxReadFailures
	// timed-out tries this still goes on to removeHost, so a stall of about 16 to
	// 19 s here can lose the client. Waiting without limit was not chosen.
	returned, e := c.returnClientPatiently(hostSession, r)
	if returned {
		_, _ = c.Server.Run("display-message", "-c", r.Client, "tireless-watcher stopped unexpectedly · "+reopenMessage)
	}
	return errors.Join(e, c.removeHost(hostSession, r))
}

// hostTable matches the key table of a host session: "tw-map-" and the 24 hex digits
// of its instance. Only names of exactly this shape are ever swept.
var hostTable = regexp.MustCompile(`^tw-map-[0-9a-f]{24}$`)

// sweepTables removes key tables left behind by a host session that went first (a
// killed map under an older build, or a crash between the two removals): a table
// named like a host's whose session no longer exists. The session is created before
// its table, so a table with no session is never one being set up. Exact names only.
func sweepTables(c Context) error {
	names, e := c.Server.Run("list-sessions", "-F", "#{session_name}")
	if e != nil {
		return e
	}
	live := map[string]bool{}
	for _, n := range strings.Fields(names) {
		live[n] = true
	}
	keys, e := c.Server.Run("list-keys")
	if e != nil {
		return e
	}
	var dead []string
	seen := map[string]bool{}
	for _, line := range strings.Split(keys, "\n") {
		f := strings.Fields(line)
		for i := 0; i+1 < len(f); i++ {
			if f[i] == "-T" {
				if t := f[i+1]; hostTable.MatchString(t) && !live[t] && !seen[t] {
					seen[t] = true
					dead = append(dead, t)
				}
				break
			}
		}
	}
	var errs []error
	for _, t := range dead {
		_, e := c.Server.Run("unbind-key", "-q", "-a", "-T", t)
		errs = append(errs, e)
	}
	return errors.Join(errs...)
}
