package canvas

import "time"

// Launch is LaunchWith at the default quiet time: what most tests start a map with.
// The product always passes its own --silence (start.go, run.go), so it lives here.
func Launch(c Context, state, executable string) error {
	return LaunchWith(c, state, executable, DefaultSilence*time.Second)
}
