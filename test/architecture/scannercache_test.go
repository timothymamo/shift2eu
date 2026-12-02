package architecture_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

// TestWorkflowsRunningAGoScannerDisableTheGoCache pins issue #627's item 3, which the maintainer adopted:
// every actions/setup-go step of a workflow that runs a Go security scanner sets cache: false, because a
// mutable Go build cache must not feed govulncheck or gosec (gosec runs inside golangci-lint, one of its
// linters). It is releasecache_test.go's check for the release workflow, whose steps already turn the cache
// off, held here for the workflows that scan, and its reader is the same one: stepsUsing hands the check
// every setup-go step of the document, whichever style the step is written in.
//
// A workflow runs a Go security scanner when a line of it that is not a comment names one of goScannerWords
// (govulncheck, gosec, or golangci-lint, the linter the workflow runs as the binary or as
// golangci/golangci-lint-action) or runs a make target of goScannerMakeTargets: make lint (golangci-lint,
// with gosec among its linters), make vuln (govulncheck) or make check (lint, test, vuln and infra-check,
// Makefile). make cover, make test, make test-e2e and make infra-check run no scanner and name none, and
// only a whole make argument counts, so make infra-check is no make check.
//
// The rule is held over the whole workflow, not over its scanning job alone, and issue #627's three steps
// say why: security.yml's setup-go steps sit in its govulncheck job and its CodeQL job, which analyses the
// Go code it builds, while ci.yml's is the Test job's, which runs no scanner of its own. setup-go's cache key
// names only the runner's OS and go.sum, so a step in any job of the workflow saves the entry the scanning
// job restores, and a step that kept the cache would leave the route issue #627 closes open from beside the
// scan. A workflow that runs no Go security scanner is held to nothing: its cache feeds no scan.
func TestWorkflowsRunningAGoScannerDisableTheGoCache(t *testing.T) {
	t.Parallel()

	root := repositoryRoot(t)

	paths, err := workflowPaths(root)
	if err != nil {
		t.Fatalf("list .github/workflows: %v", err)
	}

	if len(paths) == 0 {
		t.Fatal("no workflow under .github/workflows, so this test would hold no workflow to the rule")
	}

	// A detector that stopped reading a workflow would pass that workflow and hold nothing in it, so the
	// workflows that run a Go security scanner today are named: ci.yml's lint-target job runs golangci-lint,
	// security.yml runs govulncheck and CodeQL, and the audit's checks job runs govulncheck (issue #627). A
	// workflow that starts scanning later is held from the day it lands.
	for _, path := range []string{
		".github/workflows/ci.yml",
		".github/workflows/security.yml",
		".github/workflows/scheduled-security-audit.yml",
	} {
		if !runsGoSecurityScanner(readRepositoryFile(t, path)) {
			t.Errorf("%s runs a Go security scanner, but runsGoSecurityScanner read none: every check below would hold nothing in it", path)
		}
	}

	for _, path := range paths {
		src := readRepositoryFile(t, path)

		gaps := goScannerCacheGaps(src)

		if len(gaps) == 0 {
			continue
		}

		jobs, err := workflowJobs(string(src))
		if err != nil {
			t.Fatalf("%s: read its jobs, for the message of each gap: %v", path, err)
		}

		for _, gap := range gaps {
			id, name := workflowJobAt(jobs, gap.line)

			t.Errorf("%s:%d: the %s step of job %s needs with: cache: false, and turns no cache off: a mutable Go build cache must not feed the govulncheck or gosec run of this workflow (gosec runs inside golangci-lint), and setup-go's cache key names only the runner's OS and go.sum, so an entry any job of the workflow saves is one the scan restores (issue #627)",
				path, gap.line, gap.action, jobLabel(id, name))
		}
	}
}

// TestGoScannerCacheGaps pins the read the check above is stated in: a workflow that runs a Go security
// scanner and cannot name cache: false for the runner's setup-go step is reported at the line of the step's
// dash, and one that names it is not, whichever job of the workflow runs the scan. A workflow that runs no
// scanner requires nothing, a comment naming gosec requires nothing, and a setup-go step's cache is turned
// off by cache: false directly under its with: and by nothing else: cache: true, a step with no with: at all,
// and a cache: key under env: all leave the cache on. Every step of a scanning workflow is held, so a step in
// a job that runs no scanner is reported just the same.
func TestGoScannerCacheGaps(t *testing.T) {
	t.Parallel()

	const (
		// pin is the action's repository pin alone, for the uses: value an editor quoted.
		pin = "@0123456789abcdef0123456789abcdef01234567"
		// pinned is the form every action in the workflows has: a repository, a commit and the release it is,
		// as a trailing comment.
		pinned = pin + " # v0.0.0"
		// setup is the step the rule is about, with its pin and its Go version and no cache line.
		setup = "      - uses: actions/setup-go" + pinned + "\n        with:\n          go-version-file: go.mod\n"
		// lint is the step that runs golangci-lint, and so gosec, in a job of its own.
		lint = "      - uses: golangci/golangci-lint-action" + pinned + "\n        with:\n          version: v0.0.0\n"
	)

	tests := []struct {
		name     string
		workflow string
		want     []goCacheGap
	}{
		{
			// The one scanner the workflow names is a govulncheck run, and the setup-go step that builds what
			// it scans keeps the cache: the step is a gap.
			name: "a govulncheck job's setup-go step without cache",
			workflow: "jobs:\n  govulncheck:\n    steps:\n" + setup +
				"      - name: govulncheck\n        run: govulncheck ./...\n",
			want: []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			name: "a govulncheck job's setup-go step with cache: false",
			workflow: "jobs:\n  govulncheck:\n    steps:\n" +
				"      - uses: actions/setup-go" + pinned + "\n        with:\n          go-version-file: go.mod\n          cache: false\n" +
				"      - name: govulncheck\n        run: govulncheck ./...\n",
		},
		{
			// gosec is one of golangci-lint's linters, and make lint runs golangci-lint: the make target names
			// a scanner the workflow never spells out.
			name: "a make lint step's setup-go step without cache",
			workflow: "jobs:\n  lint:\n    steps:\n" + setup +
				"      - name: Lint\n        run: make lint\n",
			want: []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			// make check runs make lint and make vuln (Makefile): the workflow scans for both, and the step
			// keeps the cache.
			name: "a make check step's setup-go step without cache",
			workflow: "jobs:\n  check:\n    steps:\n" + setup +
				"      - name: Everything CI gates on\n        run: make check\n",
			want: []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			name: "a make vuln step's setup-go step without cache",
			workflow: "jobs:\n  vuln:\n    steps:\n" + setup +
				"      - name: Vulnerabilities\n        run: make vuln\n",
			want: []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			// A run: line may name gosec itself, the binary golangci-lint runs.
			name: "a gosec step's setup-go step without cache",
			workflow: "jobs:\n  gosec:\n    steps:\n" + setup +
				"      - name: gosec\n        run: gosec ./...\n",
			want: []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			// The lint action is golangci-lint: a workflow that runs it runs gosec inside it.
			name:     "a lint action step's setup-go step without cache",
			workflow: "jobs:\n  lint:\n    steps:\n" + setup + lint,
			want:     []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			// ci.yml's own shape, the step issue #627 names: the scan runs in a job of its own, and the step
			// in the testing job still saved the entry the lint job restores.
			name: "a setup-go step in another job of a scanning workflow",
			workflow: "jobs:\n  lint-target:\n    steps:\n" +
				"      - uses: actions/setup-go" + pinned + "\n        with:\n          go-version-file: go.mod\n          cache: false\n" + lint +
				"  test:\n    steps:\n" + setup +
				"      - name: Unit tests\n        run: make cover\n",
			want: []goCacheGap{{line: 13, action: "actions/setup-go"}},
		},
		{
			// No line of the workflow names a scanner: make cover runs go test alone, and the cache the step
			// keeps feeds no scan, so nothing is required of it.
			name: "a job without scanners, its setup-go step without cache",
			workflow: "jobs:\n  test:\n    steps:\n" + setup +
				"      - name: Unit tests\n        run: make cover\n",
		},
		{
			// make infra-check checks the OpenTofu configuration offline and runs no scanner: its target is
			// spelt infra-check, and one make argument is read whole, so it is no make check.
			name: "a make infra-check step's setup-go step without cache",
			workflow: "jobs:\n  test:\n    steps:\n" + setup +
				"      - name: OpenTofu configuration, offline\n        run: make infra-check\n",
		},
		{
			// A comment is not a line the workflow runs: naming gosec in one scans nothing.
			name: "a comment naming gosec",
			workflow: "jobs:\n  test:\n    steps:\n" + setup +
				"      # gosec runs inside golangci-lint, in lint-target\n",
		},
		{
			// A shell comment inside a run: script is no more run than a YAML one.
			name: "a shell comment naming govulncheck",
			workflow: "jobs:\n  test:\n    steps:\n" + setup +
				"      - name: Unit tests\n        run: |\n          # govulncheck runs in security.yml\n          make cover\n",
		},
		{
			name: "a setup-go step with cache: true",
			workflow: "jobs:\n  govulncheck:\n    steps:\n" +
				"      - uses: actions/setup-go" + pinned + "\n        with:\n          go-version-file: go.mod\n          cache: true\n" +
				"      - name: govulncheck\n        run: govulncheck ./...\n",
			want: []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			// A step's env: holds its environment, not its inputs: cache: false there turns nothing off.
			name: "a setup-go step with cache: false under env:",
			workflow: "jobs:\n  govulncheck:\n    steps:\n" +
				"      - uses: actions/setup-go" + pinned + "\n        env:\n          cache: false\n" +
				"      - name: govulncheck\n        run: govulncheck ./...\n",
			want: []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			name:     "a flow-style setup-go step without cache",
			workflow: "jobs:\n  govulncheck:\n    steps:\n      - {uses: actions/setup-go" + pin + ", with: {go-version-file: go.mod}}\n",
			want:     []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			name:     "a flow-style setup-go step with cache: false",
			workflow: "jobs:\n  govulncheck:\n    steps:\n      - {uses: actions/setup-go" + pin + ", with: {go-version-file: go.mod, cache: false}}\n",
		},
		{
			// The lint action's skip-cache is its own input: a setup-go step beside it still restores the Go
			// cache, so the workflow's scan reads what the step saved.
			name: "a setup-go step with skip-cache: true only, beside the lint action",
			workflow: "jobs:\n  lint:\n    steps:\n" +
				"      - uses: actions/setup-go" + pinned + "\n        with:\n          go-version-file: go.mod\n          skip-cache: true\n" + lint,
			want: []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// A gap is a value with no unexported state: two are the same step when they name the same line
			// and action, which is what the reader is pinned on.
			if diff := cmp.Diff(tc.want, goScannerCacheGaps([]byte(tc.workflow)), cmpopts.EquateComparable(goCacheGap{})); diff != "" {
				t.Errorf("goScannerCacheGaps() mismatch (-want +got):\n%s\n%q", diff, tc.workflow)
			}
		})
	}
}

// goScannerWords are the words a line outside a comment names when the workflow runs a Go security scanner:
// govulncheck, gosec, and golangci-lint, the linter gosec runs in, whether the line names the binary or the
// action that installs it. They are substrings, so a line that names one of them inside a path or a quoted
// version counts: "go install golang.org/x/vuln/cmd/govulncheck@${GOVULNCHECK_VERSION}" scans as much as
// "govulncheck ./..." fixes nothing.
var goScannerWords = []string{"govulncheck", "gosec", "golangci-lint"}

// goScannerMakeTargets are the make targets that run one of goScannerWords, read from the Makefile: lint runs
// golangci-lint, with gosec among its linters; vuln runs govulncheck; check runs lint and vuln. test, cover
// and test-e2e run go test alone, and infra-check runs dev/infra-check.sh, which scans nothing.
var goScannerMakeTargets = []string{"lint", "vuln", "check"}

// runsGoSecurityScanner reports whether the workflow runs a Go security scanner: whether any line of it,
// outside a YAML or shell comment, names one of goScannerWords or runs one of goScannerMakeTargets as a whole
// make argument. A make target counts only where make is an argument of the line too, and only spelt whole,
// so make infra-check is no make check, and a line of a run: script is read as the script it is.
func runsGoSecurityScanner(workflow []byte) bool {
	for _, raw := range strings.Split(string(workflow), "\n") {
		line := strings.TrimSpace(stripComment(raw))

		if line == "" {
			continue
		}

		for _, word := range goScannerWords {
			if strings.Contains(line, word) {
				return true
			}
		}

		if runsScannerMakeTarget(line) {
			return true
		}
	}

	return false
}

// runsScannerMakeTarget reports whether line runs one of goScannerMakeTargets: whether one of its whole
// arguments is make and a later one is a target, so that its own path or another target's name is no
// scanner.
func runsScannerMakeTarget(line string) bool {
	fields := strings.Fields(line)

	for i, field := range fields {
		if field != "make" {
			continue
		}

		for _, target := range fields[i+1:] {
			if slices.Contains(goScannerMakeTargets, target) {
				return true
			}
		}
	}

	return false
}

// stripComment returns line with a trailing YAML or shell comment removed: everything from the first # that
// starts the line or follows a blank. A # inside a word, as in ${x#y} or a URL's fragment, starts no comment
// and stays, and a # inside a quoted scalar is read as one, which only ever keeps a comment's words, never
// drops a line's own.
func stripComment(line string) string {
	for i := 1; i < len(line); i++ {
		if line[i] != '#' {
			continue
		}

		if line[i-1] == ' ' || line[i-1] == '\t' {
			return line[:i]
		}
	}

	if strings.HasPrefix(line, "#") {
		return ""
	}

	return line
}

// goScannerCacheGaps returns, in the order they run, the steps of the workflow that use actions/setup-go and
// do not set cache: false directly under their with:, when the workflow runs a Go security scanner: every
// step of it, whichever job the step is in. A workflow that runs no scanner has no gaps, and neither has a
// step whose cache: false sits under with: as setup-go's input, quoted or bare: a value other than false, a
// skip-cache: line, a cache: key under env: and a missing with: alike leave the step in the result.
func goScannerCacheGaps(workflow []byte) []goCacheGap {
	if !runsGoSecurityScanner(workflow) {
		return nil
	}

	input := cacheOffInputs[goSetupAction]

	var gaps []goCacheGap

	for _, s := range stepsUsing(workflow, goSetupAction) {
		if value, set := s.with[input.key]; !set || value != input.value {
			gaps = append(gaps, goCacheGap{line: s.line, action: s.action})
		}
	}

	return gaps
}

// workflowJobAt returns the id of the job whose block holds line of the document, and the name: the job
// reports as its check, which is empty when it reports none or when no job holds the line.
func workflowJobAt(jobs map[string][]ciLine, line int) (id, name string) {
	for _, job := range jobIDs(jobs) {
		block := jobs[job]

		if len(block) == 0 || line < block[0].num || line > block[len(block)-1].num {
			continue
		}

		return job, ciJobName(block)
	}

	return "", ""
}

// ciJobName returns the value of the name: key of a job's block: the name the job reports as its check, and
// empty when the job holds no name:.
func ciJobName(block []ciLine) string {
	indent := ciKeyIndent(block)

	for _, l := range block {
		if l.indent == indent && strings.HasPrefix(l.text, "name: ") {
			return unquoteYAMLScalar(strings.TrimSpace(strings.TrimPrefix(l.text, "name: ")))
		}
	}

	return ""
}

// jobLabel returns the job id and, when the job reports a name of its own, its name, for the message of a
// gap: the id a reader finds the job by, and the name its check runs under.
func jobLabel(id, name string) string {
	if name == "" || name == id {
		return id
	}

	return id + " (" + name + ")"
}
