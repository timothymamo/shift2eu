package lint_test

import (
	"path"
	"slices"
	"testing"
)

// gitleaksConfigs are the configuration files gitleaks reads from the scanned
// repository when nothing points it elsewhere: a .gitleaks.toml allows whole
// rules or paths, so a tracked one would make every run's scan report less than
// the history holds, for the maintainer and every agent alike.
var gitleaksConfigs = []string{".gitleaks.toml"}

// TestNoTrackedGitleaksConfigSilencesTheScan refuses a tracked gitleaks
// configuration, for the reason TestNoTrackedConfigSilencesShellcheckOrActionlint
// refuses a tracked .shellcheckrc or .github/actionlint.yml (issue #164): a
// configuration that only silences a finding is not a fix, and dev/gitleaks.sh
// refuses the same file untracked, so a tracked one must not reach main either.
// None is tracked today, so this test guards the rule: the branch that adds one
// fails here.
func TestNoTrackedGitleaksConfigSilencesTheScan(t *testing.T) {
	t.Parallel()

	refused := gitleaksConfigs

	for _, rel := range trackedFiles(t) {
		if slices.Contains(refused, rel) || slices.Contains(refused, path.Base(rel)) {
			t.Errorf("git tracks %s, which allows rules or paths in every gitleaks scan of this repository; fix the finding it would hide instead, or close it in .gitleaksignore by its full fingerprint", rel)
		}
	}
}
