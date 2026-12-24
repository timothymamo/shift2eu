package audit

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
)

// bwrapPath is bubblewrap's path on the runner, the package the model-free
// step installs from the Ubuntu archive.
const bwrapPath = "/usr/bin/bwrap"

// bwrapCheck is the start check's invocation after the program (ADR 0040, "The
// runner's user-namespace restriction"): every namespace unshared, no sandbox
// outliving the launcher, the whole filesystem read-only and GNU's true, by the
// path the model job's GNU check step checks, /usr/bin/gnutrue (issue #577):
// on ubuntu-26.04 /usr/bin/<tool> is uutils' for nearly every coreutil, but
// ADR 0040's probe found cp, rm and true still GNU's, so the path is chosen
// for the one check that holds every tool the job runs, not because the bare
// true is uutils'.
var bwrapCheck = []string{"--unshare-all", "--die-with-parent", "--ro-bind", "/", "/", "/usr/bin/gnutrue"}

// Runner checks one command, argv[0] an absolute path: it starts it and
// reports whether it started and exited 0.
type Runner interface {
	Check(ctx context.Context, argv []string) error
}

// CheckBubblewrap starts bubblewrap once, with the invocation the ADR gives,
// through runner. A start that fails is an error, whatever the cause; it is
// not retried.
func CheckBubblewrap(ctx context.Context, runner Runner) error {
	argv := append([]string{bwrapPath}, bwrapCheck...)

	if err := runner.Check(ctx, argv); err != nil {
		return fmt.Errorf("bubblewrap cannot start: %w", err)
	}

	return nil
}

// ExecRunner is the Runner of a real run: the command starts with an
// environment of PATH alone, in /, with no stdin and its output discarded.
type ExecRunner struct{}

// Check starts argv and waits for it.
func (ExecRunner) Check(ctx context.Context, argv []string) error {
	if len(argv) == 0 {
		return errors.New("check: no command")
	}

	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // G204: argv is the launcher's own fixed invocation (bwrap, sudo), never a caller's
	cmd.Env = []string{"PATH=" + searchPath}
	cmd.Dir = "/"

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("run %s: %w", argv[0], err)
	}

	return nil
}
