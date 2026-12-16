package github_test

// The race-detector fake re-execs itself with atexit_sleep_ms=0 added to
// GORACE and a marker holding GORACE's original value (fake_test.go). These
// cases pin the round trip: restoring noExitSleepEnv(env) gives back env
// exactly, GORACE unset, set empty or set with options, and in its original
// order.

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestFakeEnvironRestoresNoExitSleepEnv(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		env  []string
	}{
		{
			name: "no GORACE",
			env:  []string{"PATH=/usr/bin", "HOME=/home/example", "LANG=C.UTF-8"},
		},
		{
			name: "GORACE empty",
			env:  []string{"PATH=/usr/bin", "GORACE=", "HOME=/home/example"},
		},
		{
			name: "GORACE with options",
			env:  []string{"PATH=/usr/bin", "GORACE=halt_on_error=1 log_path=/tmp/race", "HOME=/home/example"},
		},
		{
			name: "order kept",
			env: []string{
				"FIRST=1",
				"GORACE=atexit_sleep_ms=5 log_path=/tmp/race",
				"THIRD=3",
				"FOURTH=4",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := restoredEnviron(noExitSleepEnv(tc.env))

			if diff := cmp.Diff(tc.env, got); diff != "" {
				t.Errorf("restoring noExitSleepEnv(%q) (-want +got):\n%s", tc.env, diff)
			}
		})
	}
}
