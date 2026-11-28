package canvas

import (
	"os"
	"testing"
)

// TestMain keeps the tests' own hooks blind to background jobs: the suite often runs
// inside an agent's shell, beside that agent's other jobs (bgjobs.go), and a bare
// done would otherwise read as work. TestBackgroundJob* set findJobs themselves.
func TestMain(m *testing.M) {
	findJobs = func() []int { return nil }
	os.Exit(m.Run())
}
