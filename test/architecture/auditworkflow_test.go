package architecture_test

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/timothymamo/shift2eu/test/architecture/internal/check"
)

// TestScheduledSecurityAuditWorkflow holds .github/workflows/
// scheduled-security-audit.yml to check.AuditWorkflow (PRD #175 milestone 2, ADR
// 0040): one workflow the maintainer starts by hand on main, whose three jobs
// pass two ciphertexts between them and read each secret in the one place its
// work is done. The check reads the frame (the guard condition, the concurrency
// group, permissions, the environment and the runner), the hand-offs (age, the
// two artifacts and their retention), the exact reach of every secret and the
// variable, the App's token and its permission-* inputs, the model job's
// freedom from checks and containers, the hardening step before the sandbox
// preflight, the attestation check before the image digest is trusted, and the
// pins of every action and tool. The accepted shape is the check package's
// testdata/auditworkflow/valid.yml, every case of its TestAuditWorkflow a
// mutation of it.
func TestScheduledSecurityAuditWorkflow(t *testing.T) {
	t.Parallel()

	for _, message := range check.AuditWorkflow(readRepositoryFile(t, auditWorkflow)) {
		t.Error(message)
	}
}

// auditGateBuild is the one line that builds the audit shell gate, whole. The
// check in test/architecture/internal/check/auditworkflow.go accepts this line
// and no other spelling of it (issue #1063).
const auditGateBuild = `CGO_ENABLED=0 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate`

// auditGateBuildProblem reports whether line builds the audit gate under the
// standalone count's rule (auditGateBuildLine), and when it does, what is
// wrong with it. The helper accepts exactly the one line the check accepts,
// auditGateBuild after trimming the line's leading and trailing spaces and
// tabs (issue #1063): a later assignment, a chained command, another flag,
// package or -o, a comment, a doubled space or a CR is refused.
func auditGateBuildProblem(line string) (isBuild bool, problem string) {
	if !auditGateBuildLine(line) {
		return false, ""
	}

	if strings.Trim(line, " \t") == auditGateBuild {
		return true, ""
	}

	return true, fmt.Sprintf("is not exactly %s (after trimming the line's leading and trailing spaces and tabs)", auditGateBuild)
}

// auditGateBuildLine reports whether line, one line of a workflow, is a build
// of the audit gate under the standalone count's rule (issue #1063): the line
// contains "go build" and either writes an -o value ending in /audit-gate
// (quoted or not) or names a package argument matching
// (^|/)ci/auditgate(/|/\.)?$. A comment line is counted like any other on
// purpose: a line whose trimmed text starts with # can still run inside a
// multi-line double-quoted string, where its command substitution executes
// (review round 3), and the workflow holds no comment line that builds the
// gate.
func auditGateBuildLine(line string) bool {
	if !strings.Contains(line, "go build") {
		return false
	}

	// Shell words: whitespace and the operators that separate commands.
	fields := strings.FieldsFunc(line, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(";&|()", r)
	})

	for i, field := range fields {
		if value, ok := strings.CutPrefix(field, "-o="); ok && auditGateOutput(value) {
			return true
		}

		if field == "-o" && i+1 < len(fields) && auditGateOutput(fields[i+1]) {
			return true
		}

		if auditGatePackageArg.MatchString(strings.Trim(field, `"'`)) {
			return true
		}
	}

	return false
}

// auditGateOutput reports whether value, an -o value, ends in /audit-gate,
// whether or not the shell quotes it.
func auditGateOutput(value string) bool {
	return strings.HasSuffix(strings.Trim(value, `"'`), "/audit-gate")
}

// auditGatePackageArg matches the package arguments that name the audit gate's
// package: ci/auditgate, a path ending in /ci/auditgate, and the same with a
// trailing slash or a trailing dot.
var auditGatePackageArg = regexp.MustCompile(`(^|/)ci/auditgate(/|/\.)?$`)

// auditGateBuildLines returns the 1-based numbers of the first raw line of
// every logical line of doc that auditGateBuildLine counts as a build of the
// audit gate: the workflow's one gate build and any second one, whatever its
// spelling (issue #1063). A line ending in a \ continuation is joined with the
// next, repeatedly, exactly as the check's logicalLines joins them (the
// backslash-newline is removed outright), so a build wrapped over several
// lines is counted once, at the line it starts on (review round 3). One
// trailing CR is stripped from each line before the continuation test and the
// build predicate, as the check's rawLines does, so a CRLF continuation joins
// too; the caller still gets each raw line for its exact comparison. Comment
// lines are counted too, for the reason auditGateBuildLine gives.
func auditGateBuildLines(doc string) []int {
	var found []int

	cur := ""
	start := 0
	joining := false

	for i, line := range strings.Split(doc, "\n") {
		if !joining {
			start = i + 1
		}

		line = strings.TrimSuffix(line, "\r")

		if body, ok := strings.CutSuffix(line, `\`); ok {
			cur += body
			joining = true

			continue
		}

		if auditGateBuildLine(cur + line) {
			found = append(found, start)
		}

		cur = ""
		joining = false
	}

	if joining && auditGateBuildLine(cur) {
		found = append(found, start)
	}

	return found
}

// TestScheduledSecurityAuditWorkflowBuildsAuditGateWithoutCGO pins issue #1063:
// the audit shell gate is installed root-owned and runs unsandboxed as Claude
// Code's one PreToolUse hook, so the workflow holds exactly one line that
// builds ./ci/auditgate, and that line is auditGateBuild: CGO_ENABLED=0 as the
// first env assignment on the command itself, beside GOFLAGS and GOPROXY, with
// no host C library or cgo code linked into the binary.
func TestScheduledSecurityAuditWorkflowBuildsAuditGateWithoutCGO(t *testing.T) {
	t.Parallel()

	doc := string(readRepositoryFile(t, auditWorkflow))
	lines := strings.Split(doc, "\n")

	found := auditGateBuildLines(doc)
	if len(found) != 1 {
		t.Fatalf("%s holds %d lines building the audit gate with go build (lines %v), want exactly one: a second build, in any spelling, rebuilds the gate the root-owned hook runs, with cgo on when it sets no CGO_ENABLED=0 (issue #1063, ADR 0040)",
			auditWorkflow, len(found), found)
	}

	line := lines[found[0]-1]

	if isBuild, problem := auditGateBuildProblem(line); !isBuild || problem != "" {
		t.Errorf("%s line %d builds the audit gate with %q, which %s: the gate is installed root-owned and runs unsandboxed as Claude Code's PreToolUse hook, so its build must be exactly %s (issue #1063, ADR 0040)",
			auditWorkflow, found[0], strings.TrimSpace(line), problem, auditGateBuild)
	}
}

// TestAuditGateBuildProblem pins the pure helper behind
// TestScheduledSecurityAuditWorkflowBuildsAuditGateWithoutCGO: it accepts
// exactly the one line the check accepts, auditGateBuild after trimming the
// line's leading and trailing spaces and tabs, and refuses every other
// spelling that builds the gate, with a message naming the accepted line,
// CGO_ENABLED=0 included (issue #1063).
func TestAuditGateBuildProblem(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		line        string
		wantBuild   bool
		wantProblem bool
	}{
		{
			name:      "the accepted shape",
			line:      auditGateBuild,
			wantBuild: true,
		},
		{
			name:      "the accepted shape indented in the script",
			line:      "          " + auditGateBuild,
			wantBuild: true,
		},
		{
			name:      "the accepted shape with trailing spaces and tabs",
			line:      auditGateBuild + " \t",
			wantBuild: true,
		},
		{
			name:        "a flag reorder after go build",
			line:        `CGO_ENABLED=0 GOFLAGS=-mod=readonly GOPROXY=off go build -o "${RUNNER_TEMP}/audit-gate" -trimpath ./ci/auditgate`,
			wantBuild:   true,
			wantProblem: true,
		},
		{
			name:      "another package's build is not the gate's",
			line:      `CGO_ENABLED=1 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/audit-exec" ./ci/auditexec`,
			wantBuild: false,
		},
		{
			name:        "no CGO_ENABLED assignment",
			line:        `GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate`,
			wantBuild:   true,
			wantProblem: true,
		},
		{
			name:        "CGO_ENABLED=1",
			line:        `CGO_ENABLED=1 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate`,
			wantBuild:   true,
			wantProblem: true,
		},
		{
			name:        "CGO_ENABLED=01",
			line:        `CGO_ENABLED=01 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate`,
			wantBuild:   true,
			wantProblem: true,
		},
		{
			name:        "a second CGO_ENABLED=1 after CGO_ENABLED=0",
			line:        `CGO_ENABLED=0 CGO_ENABLED=1 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate`,
			wantBuild:   true,
			wantProblem: true,
		},
		{
			name:        "CGO_ENABLED=0 not first",
			line:        `GOFLAGS=-mod=readonly CGO_ENABLED=0 GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate`,
			wantBuild:   true,
			wantProblem: true,
		},
		{
			name:        "an extra assignment after CGO_ENABLED=0",
			line:        `CGO_ENABLED=0 CC=gcc GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate`,
			wantBuild:   true,
			wantProblem: true,
		},
		{
			name:        "an extra assignment before CGO_ENABLED=0",
			line:        `CC=gcc CGO_ENABLED=0 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate`,
			wantBuild:   true,
			wantProblem: true,
		},
		{
			name:        "without GOFLAGS",
			line:        `CGO_ENABLED=0 GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate`,
			wantBuild:   true,
			wantProblem: true,
		},
		{
			name:        "without -trimpath",
			line:        `CGO_ENABLED=0 GOFLAGS=-mod=readonly GOPROXY=off go build -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate`,
			wantBuild:   true,
			wantProblem: true,
		},
		{
			name:        "another -o",
			line:        `CGO_ENABLED=0 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/other" ./ci/auditgate`,
			wantBuild:   true,
			wantProblem: true,
		},
		{
			name:        "an extra -ldflags flag",
			line:        `CGO_ENABLED=0 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -ldflags="-s -w" -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate`,
			wantBuild:   true,
			wantProblem: true,
		},
		{
			name:        "an extra -tags flag",
			line:        `CGO_ENABLED=0 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -tags netgo -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate`,
			wantBuild:   true,
			wantProblem: true,
		},
		{
			name:        "an extra -toolexec flag",
			line:        `CGO_ENABLED=0 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -toolexec /bin/true -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate`,
			wantBuild:   true,
			wantProblem: true,
		},
		{
			name:        "an extra -race flag",
			line:        `CGO_ENABLED=0 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -race -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate`,
			wantBuild:   true,
			wantProblem: true,
		},
		{
			name:        "an extra package",
			line:        `CGO_ENABLED=0 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate ./ci/auditexec`,
			wantBuild:   true,
			wantProblem: true,
		},
		{
			name:        "another package spelling with the gate's -o",
			line:        `CGO_ENABLED=0 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate/`,
			wantBuild:   true,
			wantProblem: true,
		},
		{
			name:        "a trailing # comment",
			line:        `CGO_ENABLED=0 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate # cgo off`,
			wantBuild:   true,
			wantProblem: true,
		},
		{
			name:        "double spaces between flags",
			line:        `CGO_ENABLED=0 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath  -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate`,
			wantBuild:   true,
			wantProblem: true,
		},
		{
			name:        "CRLF line end",
			line:        auditGateBuild + "\r",
			wantBuild:   true,
			wantProblem: true,
		},
		{
			name:        "a chained cgo-on second build after ;",
			line:        auditGateBuild + `; CGO_ENABLED=1 go build -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate`,
			wantBuild:   true,
			wantProblem: true,
		},
		{
			name:        "a chained cgo-on second build after &&",
			line:        auditGateBuild + ` && CGO_ENABLED=1 go build -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate`,
			wantBuild:   true,
			wantProblem: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			isBuild, problem := auditGateBuildProblem(tc.line)

			if isBuild != tc.wantBuild {
				t.Fatalf("auditGateBuildProblem(%q) isBuild = %v, want %v", tc.line, isBuild, tc.wantBuild)
			}

			if (problem != "") != tc.wantProblem {
				t.Fatalf("auditGateBuildProblem(%q) problem = %q, wantProblem = %v", tc.line, problem, tc.wantProblem)
			}

			if tc.wantProblem && !strings.Contains(problem, "CGO_ENABLED") {
				t.Errorf("auditGateBuildProblem(%q) problem = %q, want it to name CGO_ENABLED", tc.line, problem)
			}
		})
	}
}

// TestAuditGateBuildLines pins the counting rule behind
// TestScheduledSecurityAuditWorkflowBuildsAuditGateWithoutCGO (issue #1063): a
// logical line is counted when it contains "go build" and either writes an -o
// value ending in /audit-gate (quoted or not) or names a package argument
// matching (^|/)ci/auditgate(/|/\.)?$, so every spelling of a second build is
// seen and no other tool's build is.
func TestAuditGateBuildLines(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		doc  string
		want []int
	}{
		{
			name: "the accepted line alone",
			doc:  auditGateBuild + "\n",
			want: []int{1},
		},
		{
			name: "a second build later in the same script",
			doc:  auditGateBuild + "\nGOFLAGS=-mod=readonly GOPROXY=off go build -o \"${RUNNER_TEMP}/audit-gate\" ./ci/auditgate/\n",
			want: []int{1, 2},
		},
		{
			name: "a build of another tool with its own -o",
			doc:  "GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o \"${RUNNER_TEMP}/audit-exec\" ./ci/auditexec\n",
			want: nil,
		},
		{
			name: "an install of the gate names no go build",
			doc:  "sudo install -o root -g root -m 0555 \"${RUNNER_TEMP}/audit-gate\" /srv/audit/bin/audit-gate\n",
			want: nil,
		},
		{
			name: "a build of another package into an -o ending in /audit-gate",
			doc:  "go build -o \"${RUNNER_TEMP}/audit-gate\" ./ci/auditexec\n",
			want: []int{1},
		},
		{
			name: "an unquoted -o value ending in /audit-gate",
			doc:  "go build -o /somewhere/audit-gate ./ci/other\n",
			want: []int{1},
		},
		{
			name: "an -o= value ending in /audit-gate",
			doc:  "go build -o=\"${RUNNER_TEMP}/audit-gate\" ./ci/other\n",
			want: []int{1},
		},
		{
			name: "the package with a trailing slash and no -o",
			doc:  "go build ./ci/auditgate/\n",
			want: []int{1},
		},
		{
			name: "the package as a dot directory and no -o",
			doc:  "go build ./ci/auditgate/.\n",
			want: []int{1},
		},
		{
			name: "the package by its module path and no -o",
			doc:  "go build github.com/timothymamo/shift2eu/ci/auditgate\n",
			want: []int{1},
		},
		{
			name: "a subpackage of the gate is no build of the gate",
			doc:  "go build ./ci/auditgate/sub\n",
			want: nil,
		},
		{
			name: "a directory ending in ci/auditgate after a letter is no match",
			doc:  "go build ./myci/auditgate\n",
			want: nil,
		},
		{
			name: "a second build on the fourth line",
			doc:  "set -euo pipefail\n" + auditGateBuild + "\n\ngo build -o \"${RUNNER_TEMP}/audit-gate\" ./ci/auditgate/.\n",
			want: []int{2, 4},
		},
		{
			name: "a second build wrapped over a continuation counts once at its first line",
			doc:  "set -euo pipefail\nCGO_ENABLED=1 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath \\\n  -o \"${RUNNER_TEMP}/audit-gate\" ./ci/auditgate\n",
			want: []int{2},
		},
		{
			name: "a CRLF wrapped second build counts once at its first line",
			doc:  auditGateBuild + "\r\nCGO_ENABLED=1 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath \\\r\n  -o \"${RUNNER_TEMP}/audit-gate\" ./ci/auditgate\r\n",
			want: []int{1, 2},
		},
		{
			name: "a # line inside a double-quoted string still counts",
			doc:  "echo \"x\n#$(CGO_ENABLED=1 go build -o \"${RUNNER_TEMP}/audit-gate\" ./ci/auditgate)\"\n",
			want: []int{2},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := auditGateBuildLines(tc.doc); !slices.Equal(got, tc.want) {
				t.Errorf("auditGateBuildLines(%q) = %v, want %v: the count is every logical line holding go build and either an -o value ending in /audit-gate or a package argument matching (^|/)ci/auditgate(/|/\\.)?$ (issue #1063)", tc.doc, got, tc.want)
			}
		})
	}
}

// auditInstalledAge is age as the checks and publish jobs' install steps put it
// in place: the binary that step downloaded, checked against its SHA-256 pin,
// installed under the job's own bin directory in $RUNNER_TEMP, and that
// directory appended to $GITHUB_PATH. The model job installs no such age: its
// own is the root-owned /srv/audit/tools/age, and the job appends nothing to
// $GITHUB_PATH (issues #614, #627).
const auditInstalledAge = "${RUNNER_TEMP}/bin/age"

// auditEncryptStep names one of the workflow's two encrypt steps and the public
// key's variable that step encrypts to.
type auditEncryptStep struct {
	name      string
	job       string
	head      string
	recipient string
}

// auditEncryptSteps are both steps that turn a result into a ciphertext another
// job decrypts: the checks job's, to the model key, and the model job's, to the
// publish key. The model job's matters most: it runs right after the audit, in
// the one job the untrusted model's own session has run in.
var auditEncryptSteps = []auditEncryptStep{
	{
		name:      "checks-results",
		job:       "checks",
		head:      `      - name: Encrypt the checks' results to the model key`,
		recipient: `${AUDIT_MODEL_PUBLIC_KEY}`,
	},
	{
		name:      "model-result",
		job:       "model",
		head:      `      - name: Encrypt the audit's result to the publish key`,
		recipient: `${AUDIT_PUBLISH_PUBLIC_KEY}`,
	},
	{
		name:      "checks-publish",
		job:       "checks",
		head:      `      - name: Encrypt the tool outputs to the publish key`,
		recipient: `${AUDIT_PUBLISH_PUBLIC_KEY}`,
	},
}

// TestScheduledSecurityAuditWorkflowEncryptsWithTheInstalledAge pins that each of
// those two steps runs the installed age by its absolute path, not the bare word
// age, which the step's shell resolves through PATH: the checks and publish jobs'
// install steps append their bin directory to $GITHUB_PATH, so a bare age there
// is whatever the first age on the PATH is, and the ciphertext alone leaves the
// job - a binary that is not the one checked against the pin, or a PATH another
// step wrote, encrypts what the next job is to treat as the result (ADR 0040,
// issues #615, #614). The model job appends no $GITHUB_PATH entry and runs its
// own age from the root-owned /srv/audit/tools, so the same rule holds there for
// the same reason: the binary that encrypts is the one the model-free step
// installed, not one the model session could have put on a PATH.
func TestScheduledSecurityAuditWorkflowEncryptsWithTheInstalledAge(t *testing.T) {
	t.Parallel()

	lines := strings.Split(string(readRepositoryFile(t, auditWorkflow)), "\n")

	for _, tc := range auditEncryptSteps {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			start := auditStepStart(lines, tc.head)
			if start < 0 {
				t.Fatalf("%s holds no %q step: the %s job's encrypt step is the one this case reads", auditWorkflow, strings.TrimSpace(tc.head), tc.job)
			}

			step := lines[start+1 : auditStepEnd(lines, start)]

			var encrypts []string

			for _, line := range step {
				trimmed := strings.TrimSpace(line)

				if strings.HasPrefix(trimmed, "#") || !strings.Contains(trimmed, "--encrypt") {
					continue
				}

				encrypts = append(encrypts, trimmed)
			}

			if len(encrypts) != 1 {
				t.Fatalf("%s's %s job holds %d lines that encrypt in its encrypt step (%q), want the one age command that encrypts the result", auditWorkflow, tc.job, len(encrypts), encrypts)
			}

			// The command word: the quoted absolute path of the installed age,
			// or a literal absolute path. A bare name is resolved through PATH,
			// which $GITHUB_PATH fills, and is refused; so is a variable the step
			// does not set, which would expand to an empty or inherited value.
			word := strings.Trim(strings.Fields(encrypts[0])[0], `"'`)

			if word != auditInstalledAge && !strings.HasPrefix(word, "/") {
				t.Errorf("%s's %s job encrypts with %q, whose command word is %q: want age by its absolute path, %q, the binary the install step downloaded and checked against its pin, never a bare age or an unset variable the step's shell resolves through PATH (ADR 0040, issues #615, #614)",
					auditWorkflow, tc.job, encrypts[0], word, auditInstalledAge)
			}

			want := `--encrypt --recipient "` + tc.recipient + `"`

			if !strings.Contains(encrypts[0], want) {
				t.Errorf("%s's %s job encrypts with %q, want it to encrypt to the key its variable holds, %s", auditWorkflow, tc.job, encrypts[0], want)
			}
		})
	}
}

// auditStepStart returns the index of the step whose name line is head, or -1.
func auditStepStart(lines []string, head string) int {
	for i, line := range lines {
		if strings.TrimRight(line, " \t\r") == head {
			return i
		}
	}

	return -1
}

// auditStepEnd returns the index of the first line after start that ends the
// step's block: the job's next step, or the next job.
func auditStepEnd(lines []string, start int) int {
	for i := start + 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		indent := len(lines[i]) - len(strings.TrimLeft(lines[i], " \t"))

		if trimmed == "" {
			continue
		}

		if strings.HasPrefix(lines[i], "      - ") || indent <= 2 {
			return i
		}
	}

	return len(lines)
}

// auditModelToolsDir is the directory the model job's own tools live in: root-owned
// and mode 0555, beside the /srv/audit/bin wrapper and outside every directory the
// runner's user can write. The model's session runs between the step that installs
// those tools and the steps that run them, so a program in a directory the runner's
// user can write - ${RUNNER_TEMP}/bin, which the install step appended to
// $GITHUB_PATH, first on the PATH - is a program the session could plant: git, which
// actions/checkout's post step runs by PATH while its token is in the environment,
// or the age that encrypts the result, or the artifact check before it (finding M1
// of issue #614's review, ADR 0040).
const auditModelToolsDir = "/srv/audit/tools"

// auditModelTools are the programs the model job installs there and runs by that
// absolute path: the age that decrypts the checks' results and encrypts the result
// after the session, and main's launcher and artifact check.
var auditModelTools = []string{"age", "auditrun", "auditpublish"}

// auditModelToolRun is one run of a model-job tool as the job must write it: run
// matches the line whose command word is that tool's path in auditModelToolsDir,
// and its name is what the subtest and the message that reports it call the run.
type auditModelToolRun struct {
	name string
	run  *regexp.Regexp
}

// auditModelToolRuns are the model job's four runs of its three tools, each by its
// path in the root-owned directory and by no other word: the artifact check before
// the model session, the launcher in the model step, and age's decrypt and encrypt
// around it (round 2 of issue #614's review, ADR 0040). A line that names the
// installed path without running it - the hardening step's stat line, the strings
// it compares to - meets none of them, so a run that lost its path is reported
// here rather than held up by a name in a check.
var auditModelToolRuns = []auditModelToolRun{
	{
		name: "the artifact check, before the model session",
		run: regexp.MustCompile(`(?m)^[ \t]*if ! ` + regexp.QuoteMeta(auditModelToolsDir) +
			`/auditpublish artifacts -job model `),
	},
	{
		name: "the launcher, in the model step",
		run: regexp.MustCompile(`(?m)^[ \t]*if ! ` + regexp.QuoteMeta(auditModelToolsDir) +
			`/auditrun -claude-tarball `),
	},
	{
		name: "age's decrypt, before the model session",
		run: regexp.MustCompile(`\| ` + regexp.QuoteMeta(auditModelToolsDir) +
			`/age --decrypt --identity - `),
	},
	{
		name: "age's encrypt, after the model session",
		run: regexp.MustCompile(`(?m)^[ \t]*` + regexp.QuoteMeta(auditModelToolsDir) +
			`/age --encrypt --recipient "`),
	},
}

// TestScheduledSecurityAuditWorkflowRunsTheModelToolsFromTheRootOwnedDirectory
// pins the model job's half of finding M1 of issue #614's review: the step that
// installs the job's tools is a step the model session does not control, and the
// directory it installs them into is one the session cannot write. Every tool is
// installed with `/usr/bin/sudo /usr/bin/install -o root -g root -m 0555 <source> /srv/audit/tools/<tool>`
// after the directory itself is made root-owned with mode 0555, is never installed
// from a directory the runner's user can write, and is run by that absolute path
// alone: not by the word the shell resolves through PATH, and not by a path under
// $RUNNER_TEMP, whose bin directory the steps before the model session appended to
// $GITHUB_PATH. The model job holds no $GITHUB_PATH write at all, in any form.
func TestScheduledSecurityAuditWorkflowRunsTheModelToolsFromTheRootOwnedDirectory(t *testing.T) {
	t.Parallel()

	lines := auditCodeLines(auditJobLines(t, "model"))

	t.Run("the tools' directory is root-owned and read-only", func(t *testing.T) {
		t.Parallel()

		want := "/usr/bin/sudo /usr/bin/gnuinstall -d -o root -g root -m 0555 " + auditModelToolsDir

		for _, line := range lines {
			if strings.TrimSpace(line) == want {
				return
			}
		}

		t.Errorf("%s's model job holds no %q line: the directory its tools live in is made root-owned and mode 0555 before anything is installed there, or the session between them could replace a tool (ADR 0040, issue #614)", auditWorkflow, want)
	})

	for _, tool := range auditModelTools {
		t.Run("installed: "+tool, func(t *testing.T) {
			t.Parallel()

			target := auditModelToolsDir + "/" + tool

			for _, line := range lines {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "/usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0555 ") && strings.HasSuffix(trimmed, " "+target) {
					return
				}
			}

			t.Errorf("%s's model job holds no \"/usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0555 <source> %s\" line: %s is installed root-owned with mode 0555 there, never into a directory the runner's user can write (ADR 0040, issue #614)", auditWorkflow, target, tool)
		})

		t.Run("run by its installed path: "+tool, func(t *testing.T) {
			t.Parallel()

			want := auditModelToolsDir + "/" + tool

			for _, line := range lines {
				for _, offender := range auditToolUses(line, tool, want) {
					t.Errorf("%s's model job runs %s as %q: want %q, the tool installed root-owned in a directory the model session cannot write, never a word or a path its shell resolves (ADR 0040, issue #614)", auditWorkflow, tool, offender, want)
				}
			}
		})
	}

	for _, r := range auditModelToolRuns {
		t.Run("run line: "+r.name, func(t *testing.T) {
			t.Parallel()

			for _, line := range lines {
				if r.run.MatchString(line) {
					return
				}
			}

			t.Errorf("%s's model job holds no line that runs %s by its path in %s %q: the install step puts it there and the steps that run it use that path alone, never a word, a relative path or a path under $RUNNER_TEMP the shell resolves (ADR 0040, issue #614)", auditWorkflow, r.name, auditModelToolsDir, r.run)
		})
	}

	t.Run("no $GITHUB_PATH write", func(t *testing.T) {
		t.Parallel()

		for _, line := range lines {
			if strings.Contains(line, "GITHUB_PATH") {
				t.Errorf("%s's model job holds %q: want no $GITHUB_PATH write at all, so no step of the session's own PATH names a program the steps after it run (ADR 0040, issue #614)", auditWorkflow, strings.TrimSpace(line))
			}
		}
	})
}

// auditUploadAction is the one action the model job runs: the artifact upload, by its repository
// without its ref (issue #813, item 10).
const auditUploadAction = "actions/upload-artifact"

// auditActionPin matches an action's ref as the workflow pins it: a 40-hex commit, which a tag or a
// branch name is not.
var auditActionPin = regexp.MustCompile(`^[0-9a-f]{40}$`)

// auditUsesLine matches a step's uses: line in every form a step takes it, and yields the action and its
// ref: the key on a line of its own under the step's dash, or the key on the dash's line itself, which a
// count by one indentation reads as no uses: at all (issue #813, the round's audit N1).
var auditUsesLine = regexp.MustCompile(`^\s*-?\s*uses:\s*(\S+)`)

// auditModelVerifyStep is the model job's step directly before the upload: it re-reads the digests the
// manifest step recorded before the model session ran, so the action's code the upload runs is the code
// the job recorded (issue #813, item 10).
const auditModelVerifyStep = "Verify the upload action's digests"

// TestScheduledSecurityAuditWorkflowModelJobRunsOnlyTheUploadLast pins issue #627's item 1 and issue
// #813's item 10 in the shape the maintainer took for the second: an action's code is unpacked under the
// runner's own _actions/ directory, which the model session's writes could have replaced, and much of it
// runs as a post: step after the model step, by PATH lookup and with the run's ACTIONS_RUNTIME_TOKEN. A
// separate job runs on a fresh runner and cannot read the model job's own $RUNNER_TEMP, so the upload
// stays: exactly one action does, actions/upload-artifact at its pinned commit, as the model job's last
// step, directly after the step that re-reads the digests of the action's code and of the runner's node
// that runs it, which the manifest step recorded before the session. Every other action -
// actions/checkout's own included - is refused.
func TestScheduledSecurityAuditWorkflowModelJobRunsOnlyTheUploadLast(t *testing.T) {
	t.Parallel()

	lines := auditCodeLines(auditJobLines(t, "model"))

	// steps are the lines the job's steps open on, uses the lines that run an action in either form a step
	// writes one, and pins the action and its ref of each.
	var steps, uses []int

	var pins []string

	for i, line := range lines {
		if strings.HasPrefix(line, "      - ") {
			steps = append(steps, i)
		}

		if m := auditUsesLine.FindStringSubmatch(line); m != nil {
			uses = append(uses, i)
			pins = append(pins, strings.Trim(m[1], `"'`))
		}
	}

	if len(uses) != 1 {
		t.Fatalf("%s's model job holds %d uses: lines, want exactly one, the artifact upload's: a job of its own runs on a fresh runner and cannot read this job's $RUNNER_TEMP, so the upload stays, and every other action's code - unpacked under _actions/ and run by PATH lookup with the run's ACTIONS_RUNTIME_TOKEN - is what the model session's writes could have replaced (ADR 0040, issue #627, issue #813, item 10)",
			auditWorkflow, len(uses))
	}

	// pinned is the uses: value alone: the action and its ref, without the quotes a step may carry or the
	// version comment after them.
	pinned := pins[0]

	action, ref, _ := strings.Cut(pinned, "@")
	if action != auditUploadAction {
		t.Errorf("%s's model job runs the action %q, want %s alone: it is the one action whose post: step needs nothing of the model session's, and every other action, actions/checkout's own included, runs code the session's writes could have replaced (ADR 0040, issue #813, item 10)",
			auditWorkflow, action, auditUploadAction)
	}

	if !auditActionPin.MatchString(ref) {
		t.Errorf("%s's model job runs %s at the ref %q, want a 40-hex commit: a tag or a branch name is a ref the action's repository can move, so the code the upload runs is no commit the review saw (ADR 0040, issue #627)",
			auditWorkflow, action, ref)
	}

	// at is the step the upload's uses: line runs in: the last step line above it.
	at := -1

	for i, step := range steps {
		if step > uses[0] {
			break
		}

		at = i
	}

	if at < 0 {
		t.Fatalf("%s's model job holds a uses: line outside every step: the upload is a step of the job's steps: list", auditWorkflow)
	}

	if at != len(steps)-1 {
		t.Errorf("%s's model job runs the upload at step %d of %d, want it last: every step after it runs after the one action the job keeps, and the code it runs is the code the job recorded before the model session (ADR 0040, issue #813, item 10)",
			auditWorkflow, at+1, len(steps))
	}

	if at == 0 {
		t.Fatalf("%s's model job holds the upload first, want the step %q directly before it", auditWorkflow, auditModelVerifyStep)
	}

	if want := "      - name: " + auditModelVerifyStep; strings.TrimRight(lines[steps[at-1]], " \t") != want {
		t.Errorf("%s's model job's step directly before the upload is %q, want %q: the upload re-reads nothing itself, so the digests the manifest step recorded are checked in the one step before it runs, and a mismatch fails the run before the action's code runs at all (ADR 0040, issue #813, item 10)",
			auditWorkflow, strings.TrimSpace(lines[steps[at-1]]), auditModelVerifyStep)
	}
}

// auditModelRecordStep and auditModelLockStep are two of the model job's model-free steps: the one that
// records the digests of the code the upload action runs, and the one that makes that code root's, read-only
// and immutable before anything records it (issues #813 and #863).
const (
	auditModelRecordStep = "Record the upload action's digests"
	auditModelLockStep   = "Make the upload action's tree and the runner's node immutable"
)

// TestScheduledSecurityAuditWorkflowLocksTheUploadTreeBeforeRecordingIt pins issue #863's follow-up, the
// order the workflow shipped in PR #885 got wrong: the model job's step that makes the upload action's tree
// and the runner's node root's, read-only and immutable runs before "Record the upload action's digests".
// The hosted image keeps the runner's externals directory in its own cache, /opt/runner-cache/externals,
// owned by the runner's user and writable by everyone, and the record step's owner and mode checks refuse a
// target like that ("the externals target /opt/runner-cache/externals: owner 1001, mode 777"), so a job that
// records the digests first fails every hosted run: nothing may be recorded before the lock has run.
func TestScheduledSecurityAuditWorkflowLocksTheUploadTreeBeforeRecordingIt(t *testing.T) {
	t.Parallel()

	lines := auditCodeLines(auditJobLines(t, "model"))

	// steps are the lines the job's steps open on, so that each step's own lines - its head to the line before
	// the next step - are read on their own.
	var steps []int

	for i, line := range lines {
		if strings.HasPrefix(line, "      - ") {
			steps = append(steps, i)
		}
	}

	record, lock := -1, -1

	var lockLines []string

	for n, at := range steps {
		end := len(lines)

		if n+1 < len(steps) {
			end = steps[n+1]
		}

		body := lines[at:end]

		if strings.TrimRight(lines[at], " \t") == "      - name: "+auditModelRecordStep {
			record = n
		}

		// The lock step is the first step that sets the immutable flag: chattr +i is what no other step of
		// the job runs, and it is the call that keeps a locked entry from being renamed or given a new name.
		if lock < 0 && slices.ContainsFunc(body, func(line string) bool { return strings.Contains(line, "chattr +i") }) {
			lock, lockLines = n, body
		}
	}

	if record < 0 {
		t.Fatalf("%s's model job holds no step %q, want the step that records the digests of the code the upload action runs (issue #813, item 10)", auditWorkflow, auditModelRecordStep)
	}

	if lock < 0 {
		t.Fatalf("%s's model job holds no step that sets the immutable flag (chattr +i), want the step %q, which makes the upload action's tree and the runner's node root's, read-only and immutable before the model session runs (issue #863)", auditWorkflow, auditModelLockStep)
	}

	// The lock is the step that gives the trees to root and takes their write bits away, not a step that sets
	// the flag alone: a tree its owner or its group can still write is one the session can swap, whatever its
	// flag says (issue #863).
	if !slices.ContainsFunc(lockLines, func(line string) bool { return strings.Contains(line, "chown -R root:root") }) {
		t.Errorf("%s's model job's step %q gives nothing to root, want chown -R root:root over the upload action's tree and each node's directory: a tree the runner's user owns is one the session can replace (issue #863)",
			auditWorkflow, auditModelLockStep)
	}

	if !slices.ContainsFunc(lockLines, func(line string) bool {
		return strings.Contains(line, "chmod -R ") &&
			(strings.Contains(line, "a-w") || strings.Contains(line, "go-w") || strings.Contains(line, "o-w"))
	}) {
		t.Errorf("%s's model job's step %q takes no write bit away, want chmod -R a-w or chmod -R go-w over the upload action's tree and each node's directory: a tree its group or the world can write is one the session can replace between the verify step and the upload (issue #863)",
			auditWorkflow, auditModelLockStep)
	}

	if lock > record {
		t.Errorf("%s's model job runs the step %q at step %d of %d, after the step %q at step %d, want the lock first: the hosted image keeps the runner's externals directory at /opt/runner-cache/externals, owned by the runner's user and writable by everyone, and the record step refuses it (\"the externals target /opt/runner-cache/externals: owner 1001, mode 777\"), so nothing may be recorded before the lock has run (issue #863)",
			auditWorkflow, auditModelLockStep, lock+1, len(steps), auditModelRecordStep, record+1)
	}
}

// TestAuditUsesLineReadsEveryForm pins the read the one-action rule counts: a step whose uses: sits on the
// dash's line is one action counted, not none, so a second action written in that form cannot pass the
// model job's rule unseen (issue #813, item 10, the round's audit N1).
func TestAuditUsesLineReadsEveryForm(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		line string
		// want is the action and its ref the line yields, empty for a line that runs no action.
		want string
	}{
		{
			name: "the key on its own line under the dash",
			line: "        uses: actions/upload-artifact@0123456789abcdef0123456789abcdef01234567 # v7.0.2",
			want: "actions/upload-artifact@0123456789abcdef0123456789abcdef01234567",
		},
		{
			name: "the key on the dash's line",
			line: "      - uses: actions/upload-artifact@0123456789abcdef0123456789abcdef01234567 # v7.0.2",
			want: "actions/upload-artifact@0123456789abcdef0123456789abcdef01234567",
		},
		{
			name: "a value an editor put in quotes",
			line: "        uses: \"actions/checkout@0123456789abcdef0123456789abcdef01234567\"",
			want: "actions/checkout@0123456789abcdef0123456789abcdef01234567",
		},
		{
			name: "a line that runs no action",
			line: "      - name: Run the audit in Claude Code's sandbox",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var got string

			if m := auditUsesLine.FindStringSubmatch(tc.line); m != nil {
				got = strings.Trim(m[1], `"'`)
			}

			if got != tc.want {
				t.Errorf("the uses: read of %q = %q, want %q: a step's uses: is one action wherever a step writes it, and the model job's count must see every form (issue #813, item 10, the round's audit N1)", tc.line, got, tc.want)
			}
		})
	}
}

// TestScheduledSecurityAuditWorkflowModelJobReadsOnlyActions pins the permissions
// half of issue #627's second review finding against the workflow itself: the
// model job fetches the audited commit itself, from the public repository with no
// credential, and the only thing it reads with GITHUB_TOKEN is the run's artifact
// listing and the checks' ciphertext download, which are the actions scope. No
// checkout action reads the repository's files with the token any more, so
// contents is no scope of the job's: the token reaches no further than the one read
// its steps make.
func TestScheduledSecurityAuditWorkflowModelJobReadsOnlyActions(t *testing.T) {
	t.Parallel()

	var scopes []string

	inPermissions := false

	for _, line := range auditJobLines(t, "model") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}

		indent := len(line) - len(strings.TrimLeft(line, " \t"))

		switch {
		case trimmed == "permissions:":
			inPermissions = true

			continue
		case inPermissions && trimmed != "" && indent <= 4:
			inPermissions = false
		}

		if inPermissions && trimmed != "" {
			scopes = append(scopes, trimmed)
		}
	}

	if len(scopes) != 1 || scopes[0] != "actions: read" {
		t.Errorf("%s's model job's permissions hold %q, want only \"actions: read\": the job fetches the audited commit itself with no credential, so its token reads the run's artifacts and nothing else, and contents is a scope no step of it needs (ADR 0040, issue #627)",
			auditWorkflow, scopes)
	}
}

// auditGitWords returns the words of line that start a command, read through the
// shell's punctuation: the separator set holds neither / nor =, so a path such as
// /usr/bin/git stays one word and a bare git is a word of its own.
func auditGitWords(line string) []string {
	return strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(" \t\n\"';&|()", r) })
}

// auditHasWord reports whether words holds want.
func auditHasWord(words []string, want string) bool {
	for _, word := range words {
		if word == want {
			return true
		}
	}

	return false
}

// TestScheduledSecurityAuditWorkflowFetchesTheAuditedCommitWithGitByPath pins the
// second half of issue #627's item 1 against the workflow itself: the model job
// fetches the audited commit itself, with /usr/bin/git by its absolute path - so
// no action and no post: step runs in it, and no step of the session's own PATH
// resolves the git that fetches - and that fetch settles no credential in the
// repository it makes: no http.extraheader, and no token of the run's. No line of
// the job runs git by the bare word.
func TestScheduledSecurityAuditWorkflowFetchesTheAuditedCommitWithGitByPath(t *testing.T) {
	t.Parallel()

	lines := auditCodeLines(auditJobLines(t, "model"))

	// byPath are the job's runs of git by its absolute path, one word a run:
	// init, fetch, checkout.
	runs := map[string]bool{}

	// credentials are the words a git run must not carry: the header a clone
	// would settle in .git/config, and the job's own tokens.
	credentials := []string{"extraheader", "github.token", "GITHUB_TOKEN", "OAUTH_TOKEN"}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		words := auditGitWords(line)

		if auditHasWord(words, "git") {
			t.Errorf("%s's model job runs git by the bare word (%q), which the step's shell resolves through PATH: want /usr/bin/git, the absolute path no step before the session can put a program of its own at (ADR 0040, issue #627)", auditWorkflow, trimmed)
		}

		if !auditHasWord(words, "/usr/bin/git") {
			continue
		}

		for _, credential := range credentials {
			if strings.Contains(line, credential) {
				t.Errorf("%s's model job runs git with %q in its line (%q), want no credential: the fetch settles none in the repository it makes, so no git the model session could have replaced reads one out of it (ADR 0040, issue #627)", auditWorkflow, credential, trimmed)
			}
		}

		for _, run := range []string{"init", "fetch", "checkout"} {
			if auditHasWord(words, run) {
				runs[run] = true
			}
		}
	}

	for _, run := range []string{"init", "fetch", "checkout"} {
		if !runs[run] {
			t.Errorf("%s's model job holds no line that runs /usr/bin/git %s: the job fetches the audited commit itself, with git by its absolute path, so that no action's post: step fetches it with the run's token in its environment (ADR 0040, issue #627)", auditWorkflow, run)
		}
	}

	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "github.sha") {
		t.Errorf("%s's model job names no ${{ github.sha }}: the fetch reads the commit the run started on (ADR 0040, issue #627)", auditWorkflow)
	}

	if strings.Contains(joined, "extraheader") {
		t.Errorf("%s's model job holds %q, want none: the fetch settles no credential in the repository it makes, so no git the model session could have replaced reads one out of it (ADR 0040, issue #627)", auditWorkflow, "extraheader")
	}
}

// auditToolSeparators are the shell's punctuation besides whitespace, and its
// quotes: a word ends at each of them, so a tool named after a ; or a |, as the
// right side of an &&, in a $(...) or between backticks, and a tool named in an
// assignment's value are each read as the word they are (round 2 of issue #614's
// review).
const auditToolSeparators = " \t\n\"';&|()<>=`"

// auditToolUses returns, for tool, every word of line that runs it as something
// other than want: the bare word, which the step's shell resolves through PATH, a
// relative path such as ci/auditrun or bin/age, which it resolves against the
// checkout, and any absolute path that names it, ${RUNNER_TEMP}/bin's and an
// assignment's value included. A line that installs, unpacks or builds the tool is
// no use of it: the install moves a file and the build names the package it
// compiles, and neither runs the tool.
func auditToolUses(line, tool, want string) []string {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "/usr/bin/sudo /usr/bin/gnuinstall ") || strings.HasPrefix(trimmed, "install ") ||
		strings.HasPrefix(trimmed, "tar ") || strings.Contains(trimmed, "go build ") {
		return nil
	}

	fields := strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(auditToolSeparators, r) })

	var uses []string

	for i, word := range fields {
		// A build's output is where the binary is made, not a program the
		// step runs.
		if i > 0 && fields[i-1] == "-o" {
			continue
		}

		switch {
		case word == want:
			continue
		case word == tool:
			uses = append(uses, word)
		case strings.HasSuffix(word, "/"+tool):
			uses = append(uses, word)
		}
	}

	return uses
}

// auditJobLines returns the lines of the job key, from its own "  <key>:" line to
// the line before the next job.
func auditJobLines(t *testing.T, key string) []string {
	t.Helper()

	lines := strings.Split(string(readRepositoryFile(t, auditWorkflow)), "\n")

	start := auditStepStart(lines, "  "+key+":")
	if start < 0 {
		t.Fatalf("%s holds no %s job: the job's own lines are what this check reads", auditWorkflow, key)
	}

	end := len(lines)

	for i := start + 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		indent := len(lines[i]) - len(strings.TrimLeft(lines[i], " \t"))

		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		if indent <= 2 {
			end = i

			break
		}
	}

	return lines[start:end]
}

// auditCodeLines returns the lines that are no comment line: a comment names no
// command, and what a job's comments say about a tool is documentation.
func auditCodeLines(lines []string) []string {
	out := make([]string, 0, len(lines))

	for _, line := range lines {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			out = append(out, line)
		}
	}

	return out
}

// TestScheduledSecurityAuditWorkflowDecryptsTheModelResultWithTheInstalledAge
// pins the publish job's half of the same finding: its decrypt step runs age too,
// and a bare age is whatever the first age on the PATH is. The publish job is a
// fresh runner with no untrusted step before that decrypt, so the install step's
// own bin directory in $RUNNER_TEMP is where its age goes, and the decrypt step
// runs that binary by its absolute path.
func TestScheduledSecurityAuditWorkflowDecryptsTheModelResultWithTheInstalledAge(t *testing.T) {
	t.Parallel()

	lines := strings.Split(string(readRepositoryFile(t, auditWorkflow)), "\n")

	for _, tc := range []struct {
		name string
		head string
	}{
		{name: "the model's result", head: `      - name: Decrypt the model's result`},
		{name: "the tool outputs", head: `      - name: Decrypt the tool outputs`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			start := auditStepStart(lines, tc.head)
			if start < 0 {
				t.Fatalf("%s holds no publish job decrypt step named %q: the step is the one this case reads", auditWorkflow, tc.name)
			}

			step := lines[start+1 : auditStepEnd(lines, start)]

			var decrypts []string

			for _, line := range step {
				trimmed := strings.TrimSpace(line)

				if strings.HasPrefix(trimmed, "#") || !strings.Contains(trimmed, "--decrypt") {
					continue
				}

				decrypts = append(decrypts, trimmed)
			}

			if len(decrypts) != 1 {
				t.Fatalf("%s's publish job holds %d lines that decrypt in its %s step (%q), want the one age command that decrypts %s", auditWorkflow, len(decrypts), tc.name, decrypts, tc.name)
			}

			// The command word: the first word after the last pipe, which is where the
			// private key on stdin comes from. A bare name is resolved through PATH and
			// is refused, as is a variable the step does not set.
			command := decrypts[0]
			piped := command[strings.LastIndex(command, "|")+1:]
			word := strings.Trim(strings.Fields(piped)[0], `"'`)

			if word != auditInstalledAge && !strings.HasPrefix(word, "/") {
				t.Errorf("%s's publish job decrypts with %q, whose command word is %q: want age by its absolute path, %q, the binary the install step downloaded and checked against its pin, never a bare age the step's shell resolves through PATH (ADR 0040, issues #615, #614)",
					auditWorkflow, command, word, auditInstalledAge)
			}
		})
	}
}

// auditPublishPathFlags are the flags of an auditpublish invocation whose value is
// a path: the result, the reports directory, the two programs the step runs and
// the run's temporary directory. -job is the one flag whose value is no path.
var auditPublishPathFlags = map[string]bool{
	"-result":   true,
	"-reports":  true,
	"-tools":    true,
	"-gh":       true,
	"-gitleaks": true,
	"-tmp":      true,
}

// auditInvocation is one auditpublish invocation of the workflow: the line it
// runs on, its subcommand, and its command line's words after the subcommand,
// each as the shell splits it, its quotes kept.
type auditInvocation struct {
	line   int
	sub    string
	words  []string
	source string
}

// TestScheduledSecurityAuditWorkflowNamesPublishPathsAbsolutely pins that every
// path flag of every auditpublish invocation of the workflow is absolute: a
// value that starts with /, ${RUNNER_TEMP}/ or ${GITHUB_WORKSPACE}/, quoted or
// not (issue #640).
//
// The reports directory is the one that matters: LoadPrevious refuses a
// directory that is not absolute and clean (publish.ErrConfig), so a relative
// -reports docs/security/audits fails every scheduled run before it reads a
// report, and the run's one line names the configuration alone. The step runs
// in the checkout, so the absolute form of that directory is the checkout's own,
// ${GITHUB_WORKSPACE}/docs/security/audits.
func TestScheduledSecurityAuditWorkflowNamesPublishPathsAbsolutely(t *testing.T) {
	t.Parallel()

	invocations := auditPublishInvocations(string(readRepositoryFile(t, auditWorkflow)))
	if len(invocations) == 0 {
		t.Fatalf("%s holds no auditpublish invocation: the workflow runs the publish program in its three jobs", auditWorkflow)
	}

	seen := map[string]bool{}

	for _, inv := range invocations {
		seen[inv.sub] = true

		if len(inv.words)%2 != 0 {
			t.Errorf("%s line %d: %s holds the words %q after its subcommand, want a flag and a value each: the line is %q",
				auditWorkflow, inv.line, inv.sub, inv.words, inv.source)

			continue
		}

		for i := 0; i < len(inv.words); i += 2 {
			flag, value := inv.words[i], inv.words[i+1]

			if flag == "-job" {
				continue
			}

			if !auditPublishPathFlags[flag] {
				t.Errorf("%s line %d: %s holds the flag %q, which this check does not know: the path flags are %v, so a new flag is classified here as a path or as no path",
					auditWorkflow, inv.line, inv.sub, flag, auditPublishPathFlags)

				continue
			}

			if !absoluteShellPath(value) {
				t.Errorf("%s line %d: %s gives %s the value %q, want an absolute and clean path: one that starts with /, ${RUNNER_TEMP}/ or ${GITHUB_WORKSPACE}/ with no empty, . or .. segment and no trailing / after it, unquoted or in one matching pair of quotes (issues #640 and #655: the core refuses a path that is not absolute and clean, so the run fails before it reads or publishes anything)\n  %s",
					auditWorkflow, inv.line, inv.sub, flag, value, inv.source)
			}
		}
	}

	if !seen["publish"] {
		t.Errorf("%s's auditpublish invocations %v hold no publish one: the publish job's step is the one -reports belongs to", auditWorkflow, invocations)
	}
}

// auditPublishRun matches one auditpublish invocation: the program, whose path
// may be quoted, then the subcommand, then its command line.
var auditPublishRun = regexp.MustCompile(`auditpublish"?\s+(artifacts|image|publish)\b(.*)$`)

// auditPublishInvocations returns every auditpublish invocation of the
// document, in its order. A comment line runs nothing, and a word that ends the
// command (a pipe, &&, ||, ; or a shell keyword) ends the invocation's words.
func auditPublishInvocations(document string) []auditInvocation {
	var out []auditInvocation

	for i, line := range strings.Split(document, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}

		m := auditPublishRun.FindStringSubmatch(trimmed)
		if m == nil {
			continue
		}

		out = append(out, auditInvocation{
			line:   i + 1,
			sub:    m[1],
			words:  shellWordsUntilEnd(m[2]),
			source: trimmed,
		})
	}

	return out
}

// shellWordsUntilEnd splits a shell command's words at its spaces, keeping a
// double-quoted run together and its quotes, and stops at the word that ends
// the command: a pipe, &&, ||, ; or one of the shell's keywords.
func shellWordsUntilEnd(command string) []string {
	var (
		out    []string
		word   strings.Builder
		quoted bool
	)

	flush := func() {
		if word.Len() == 0 {
			return
		}

		out = append(out, word.String())
		word.Reset()
	}

	for _, r := range command {
		switch {
		case r == '"':
			quoted = !quoted
			word.WriteRune(r)
		case (r == ' ' || r == '\t') && !quoted:
			flush()
		case !quoted && (r == ';' || r == '|' || r == '&'):
			flush()

			return out
		default:
			word.WriteRune(r)
		}
	}

	flush()

	return out
}

// absoluteShellPath reports whether value is an absolute and clean shell path,
// unquoted or in one matching pair of double or single quotes: one that starts
// with /, ${RUNNER_TEMP}/ or ${GITHUB_WORKSPACE}/ followed by a clean tail, or
// is one of the two variables whole (its own directory). The two variables are
// the runner's own absolute directories. The tail after each of the three
// roots has no empty, . or .. segment and no trailing /, since the core
// refuses a result or reports path that is not absolute and clean (issue
// #655). A value whose quotes do not pair up is refused.
func absoluteShellPath(value string) bool {
	unquoted, ok := unquoteShellValue(value)
	if !ok {
		return false
	}

	if unquoted == "${RUNNER_TEMP}" || unquoted == "${GITHUB_WORKSPACE}" {
		return true
	}

	for _, root := range []string{"/", "${RUNNER_TEMP}/", "${GITHUB_WORKSPACE}/"} {
		if tail, ok := strings.CutPrefix(unquoted, root); ok {
			return cleanPathTail(tail)
		}
	}

	return false
}

// unquoteShellValue strips one matching pair of double or single quotes from
// value. It reports false when a quote at either end has no matching quote at
// the other end.
func unquoteShellValue(value string) (string, bool) {
	isQuote := func(b byte) bool { return b == '"' || b == '\'' }

	if value == "" {
		return value, true
	}

	first, last := value[0], value[len(value)-1]

	switch {
	case isQuote(first) && len(value) >= 2 && first == last:
		return value[1 : len(value)-1], true
	case isQuote(first) || isQuote(last):
		return "", false
	default:
		return value, true
	}
}

// cleanPathTail reports whether tail, the part of a path after its root, has
// no empty, . or .. segment, which also refuses an empty tail and a trailing /.
func cleanPathTail(tail string) bool {
	for segment := range strings.SplitSeq(tail, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}

	return true
}

// auditToolOutputPaths are the only files the checks-publish archive carries:
// the tool outputs the publish program binds a tool rule id to (issue #1044,
// decision B0a).
var auditToolOutputPaths = []string{
	"workflows/zizmor.json",
	"workflows/actionlint.json",
	"scorecard/scorecard.json",
	"govulncheck/module.json",
	"osv-scanner/scan.json",
	"binary-vulnerabilities/*.json",
	"image-scan/image.json",
	"image-scan/sbom.json",
	"gitleaks/history.json",
}

// TestScheduledSecurityAuditWorkflowChecksPublishHoldsOnlyToolOutputs pins
// decision B0a's checks job side: a second archive, checks-publish.age,
// encrypts to vars.AUDIT_PUBLISH_PUBLIC_KEY a tarball holding ONLY the tool
// outputs, and uploads it as checks-publish. The model job stays out of the
// evidence chain, so the publish job decrypts the tool outputs the checks job
// produced.
func TestScheduledSecurityAuditWorkflowChecksPublishHoldsOnlyToolOutputs(t *testing.T) {
	t.Parallel()

	lines := auditCodeLines(auditJobLines(t, "checks"))

	encryptHead := "      - name: Encrypt the tool outputs to the publish key"
	start := auditStepStart(lines, encryptHead)
	if start < 0 {
		t.Fatalf("%s's checks job holds no %q step: the checks job encrypts the tool outputs to the publish key (issue #1044, decision B0a)", auditWorkflow, strings.TrimPrefix(encryptHead, "      - name: "))
	}

	step := lines[start+1 : auditStepEnd(lines, start)]
	joined := strings.Join(step, "\n")

	if !strings.Contains(joined, "AUDIT_PUBLISH_PUBLIC_KEY: ${{ vars.AUDIT_PUBLISH_PUBLIC_KEY }}") {
		t.Errorf("%s's %q step reads no AUDIT_PUBLISH_PUBLIC_KEY from vars: want the publish key's public half in its step-level env:, so only the publish job decrypts the tool outputs (issue #1044, decision B0a)", auditWorkflow, strings.TrimPrefix(encryptHead, "      - name: "))
	}

	const tarStart = `(cd "${results}" && tar --ignore-failed-read -cf "${RUNNER_TEMP}/checks-publish.tar" \`

	var files []string

	collecting := false

	for _, line := range step {
		trimmed := strings.TrimSpace(line)

		if !collecting {
			if trimmed == tarStart {
				collecting = true
			}

			continue
		}

		if strings.HasSuffix(trimmed, "\\") {
			files = append(files, strings.TrimSpace(strings.TrimSuffix(trimmed, "\\")))

			continue
		}

		if !strings.HasSuffix(trimmed, ")") {
			t.Errorf("%s's checks-publish tar line ends %q, want its subshell closed with ): the tar runs inside ${results} so bash expands binary-vulnerabilities/*.json there (issue #1044)", auditWorkflow, trimmed)

			break
		}

		files = append(files, strings.TrimSuffix(trimmed, ")"))

		break
	}

	if !collecting {
		t.Fatalf("%s's checks job's %q step holds no tar line %q: the tar runs in a subshell inside ${results} so the binary-vulnerabilities/*.json glob expands there (issue #1044)", auditWorkflow, strings.TrimPrefix(encryptHead, "      - name: "), tarStart)
	}

	if !slices.Equal(files, auditToolOutputPaths) {
		t.Errorf("%s's checks-publish tarball holds %q, want exactly the tool outputs %q: the archive carries ONLY the tool outputs, never the rest of the checks' results (issue #1044, decision B0a)", auditWorkflow, files, auditToolOutputPaths)
	}

	ageLine := `"${RUNNER_TEMP}/bin/age" --encrypt --recipient "${AUDIT_PUBLISH_PUBLIC_KEY}" --output "${RUNNER_TEMP}/checks-publish.age" "${RUNNER_TEMP}/checks-publish.tar"`
	if !strings.Contains(joined, ageLine) {
		t.Errorf("%s's checks job holds no %q line: want the installed age encrypting the tool outputs' tarball to the publish key as checks-publish.age (issue #1044, decision B0a)", auditWorkflow, ageLine)
	}

	uploadHead := "      - name: Upload the tool outputs' ciphertext"
	uploadStart := auditStepStart(lines, uploadHead)
	if uploadStart < 0 {
		t.Fatalf("%s's checks job holds no %q step: the checks job uploads the tool outputs' ciphertext as checks-publish (issue #1044, decision B0a)", auditWorkflow, strings.TrimPrefix(uploadHead, "      - name: "))
	}

	upload := strings.Join(lines[uploadStart+1:auditStepEnd(lines, uploadStart)], "\n")

	for _, want := range []string{
		"name: checks-publish",
		"path: ${{ runner.temp }}/checks-publish.age",
		"retention-days: 1",
		"if-no-files-found: error",
	} {
		if !strings.Contains(upload, want) {
			t.Errorf("%s's %q step holds no %q line: the checks-publish artifact is the ciphertext alone, kept one day (issue #1044, decision B0a)", auditWorkflow, strings.TrimPrefix(uploadHead, "      - name: "), want)
		}
	}
}

// TestScheduledSecurityAuditWorkflowChecksPublishTarIgnoresMissingToolOutputs
// pins decision B7: a tool output a run could not produce is absent from the
// results directory, and the checks-publish tar line still exits 0 and archives
// the tool outputs that are present, so a missing output refuses only the
// findings that need it and never the whole audit.
func TestScheduledSecurityAuditWorkflowChecksPublishTarIgnoresMissingToolOutputs(t *testing.T) {
	t.Parallel()

	tarVersion := exec.CommandContext(t.Context(), "tar", "--version")
	tarVersion.Env = auditMinimalEnv("")

	version, err := tarVersion.CombinedOutput()
	if err != nil || !strings.Contains(string(version), "GNU tar") {
		t.Skipf("GNU tar is not available: tar --version = %q, %v", version, err)
	}

	lines := strings.Split(string(readRepositoryFile(t, auditWorkflow)), "\n")
	encryptHead := "      - name: Encrypt the tool outputs to the publish key"
	start := auditStepStart(lines, encryptHead)
	if start < 0 {
		t.Fatalf("%s's checks job holds no %q step", auditWorkflow, strings.TrimPrefix(encryptHead, "      - name: "))
	}

	step := lines[start+1 : auditStepEnd(lines, start)]

	const tarStart = `(cd "${results}" && tar --ignore-failed-read -cf "${RUNNER_TEMP}/checks-publish.tar" \`

	var tarLines []string

	collecting := false

	for _, line := range step {
		trimmed := strings.TrimSpace(line)

		if !collecting {
			if trimmed == tarStart {
				collecting = true
				tarLines = append(tarLines, trimmed)

				if !strings.HasSuffix(trimmed, "\\") {
					break
				}
			}

			continue
		}

		tarLines = append(tarLines, trimmed)

		if !strings.HasSuffix(trimmed, "\\") {
			break
		}
	}

	if len(tarLines) == 0 {
		t.Fatalf("%s's %q step holds no tar line %q: the tar runs in a subshell inside ${results} so the binary-vulnerabilities/*.json glob expands there (issue #1044)", auditWorkflow, strings.TrimPrefix(encryptHead, "      - name: "), tarStart)
	}

	script := "set -euo pipefail\nresults=\"${RUNNER_TEMP}/results\"\n" + strings.Join(tarLines, "\n") + "\n"

	cases := []struct {
		name        string
		present     []string
		binaryScans []string
	}{
		{
			name: "the present tool outputs and two binary scans",
			present: []string{
				"workflows/zizmor.json",
				"workflows/actionlint.json",
				"scorecard/scorecard.json",
				"govulncheck/module.json",
				"binary-vulnerabilities/a.json",
				"binary-vulnerabilities/b.json",
				"gitleaks/history.json",
			},
			binaryScans: []string{"binary-vulnerabilities/a.json", "binary-vulnerabilities/b.json"},
		},
		{
			name: "all tool outputs missing and no binary-vulnerabilities directory",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			resultDir := t.TempDir()
			results := filepath.Join(resultDir, "results")

			if err := os.MkdirAll(results, 0o750); err != nil {
				t.Fatalf("create %s: %v", results, err)
			}

			for _, rel := range tc.present {
				path := filepath.Join(results, filepath.FromSlash(rel))
				if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
					t.Fatalf("create %s: %v", filepath.Dir(path), err)
				}

				if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
					t.Fatalf("write %s: %v", path, err)
				}
			}

			cmd := exec.CommandContext(t.Context(), "bash", "-c", script)
			cmd.Dir = t.TempDir()
			cmd.Env = auditMinimalEnv(resultDir)

			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("the checks-publish tar line failed: %v\n%s", err, out)
			}

			archive := filepath.Join(resultDir, "checks-publish.tar")
			listCmd := exec.CommandContext(t.Context(), "tar", "-tf", archive)
			listCmd.Env = auditMinimalEnv("")

			list, err := listCmd.Output()
			if err != nil {
				t.Fatalf("list %s: %v", archive, err)
			}

			got := strings.Fields(string(list))
			slices.Sort(got)

			want := slices.Clone(tc.present)
			slices.Sort(want)

			if !slices.Equal(got, want) {
				t.Errorf("the checks-publish archive holds %q, want exactly the present tool outputs %q: a missing output is a warning only and the binary-vulnerabilities glob expands inside the results directory (issue #1044, decisions B0a and B7)", got, want)
			}

			for _, rel := range tc.binaryScans {
				if !slices.Contains(got, rel) {
					t.Errorf("the checks-publish archive lacks %q (%q): bash expands binary-vulnerabilities/*.json inside the results directory, so both binary scans reach the archive (issue #1044)", rel, got)
				}
			}
		})
	}
}

// TestScheduledSecurityAuditWorkflowPublishJobDecryptsAndUsesTheToolOutputs
// pins decision B0a's publish job side: the artifact listing's checks-publish
// entry is downloaded bound to its ID and digest as model-result is, decrypted
// under RUNNER_TEMP, and passed as -tools to both the image and the publish
// runs; and the image step's tool check runs before the App's write token is
// minted.
func TestScheduledSecurityAuditWorkflowPublishJobDecryptsAndUsesTheToolOutputs(t *testing.T) {
	t.Parallel()

	document := string(readRepositoryFile(t, auditWorkflow))
	raw := strings.Split(document, "\n")
	lines := auditCodeLines(auditJobLines(t, "publish"))
	joined := strings.Join(lines, "\n")

	for _, name := range []string{"model-result", "checks-publish"} {
		for _, want := range []string{
			fmt.Sprintf(`id="$(jq -er '.[] | select(.name == "%s") | .id' "${artifact}")"`, name),
			fmt.Sprintf(`digest="$(jq -er '.[] | select(.name == "%s") | .digest' "${artifact}")"`, name),
			fmt.Sprintf(`gh api "repos/${GITHUB_REPOSITORY}/actions/artifacts/${id}/zip" > "${RUNNER_TEMP}/%s.zip"`, name),
			// The coreutils by GNU's paths (issue #577).
			fmt.Sprintf(`echo "${digest#sha256:}  ${RUNNER_TEMP}/%s.zip" | /usr/bin/gnusha256sum --check --strict -`, name),
			fmt.Sprintf(`/usr/bin/gnumkdir "${RUNNER_TEMP}/%s"`, name),
			fmt.Sprintf(`unzip -q "${RUNNER_TEMP}/%s.zip" -d "${RUNNER_TEMP}/%s"`, name, name),
			fmt.Sprintf(`if [ "$(/usr/bin/gnuls -A "${RUNNER_TEMP}/%s")" != %s.age ]; then`, name, name),
		} {
			if !strings.Contains(joined, want) {
				t.Errorf("%s's publish job holds no %q line: it downloads %s from the checked artifact.json's own ID and digest, checks its sha256, and unpacks its one ciphertext (issue #1044, decision B0a)", auditWorkflow, want, name)
			}
		}
	}

	decryptHead := "      - name: Decrypt the tool outputs"

	decryptStart := auditStepStart(lines, decryptHead)
	if decryptStart < 0 {
		t.Fatalf("%s's publish job holds no %q step: the publish job decrypts the checks-publish archive under RUNNER_TEMP (issue #1044, decision B0a)", auditWorkflow, strings.TrimPrefix(decryptHead, "      - name: "))
	}

	decryptLines := lines[decryptStart+1 : auditStepEnd(lines, decryptStart)]
	decrypt := strings.Join(decryptLines, "\n")

	if !slices.Contains(decryptLines, "        timeout-minutes: 2") {
		t.Errorf("%s's %q step holds no \"timeout-minutes: 2\" line: want 2 minutes so the publish job's steps, with its 5 minutes of set-up and post steps, leave 3 minutes of slack under its 95 (issues #1044 and #577)", auditWorkflow, strings.TrimPrefix(decryptHead, "      - name: "))
	}

	for _, want := range []string{
		`${RUNNER_TEMP}/bin/age`,
		`--decrypt --identity - --output "${RUNNER_TEMP}/tools.tar" "${RUNNER_TEMP}/checks-publish/checks-publish.age"`,
		`tar -tvf "${RUNNER_TEMP}/tools.tar" > "${RUNNER_TEMP}/tools.types"`,
		`tar -tf "${RUNNER_TEMP}/tools.tar" > "${RUNNER_TEMP}/tools.names"`,
		`types=0`,
		`grep -v '^-' "${RUNNER_TEMP}/tools.types" > /dev/null || types=$?`,
		`[ "${types}" -le 1 ] || exit 1`,
		`names=0`,
		`grep -Ev '^(workflows/(zizmor|actionlint)\.json|scorecard/scorecard\.json|govulncheck/module\.json|osv-scanner/scan\.json|binary-vulnerabilities/[^/]+\.json|image-scan/(image|sbom)\.json|gitleaks/history\.json)$' "${RUNNER_TEMP}/tools.names" > /dev/null || names=$?`,
		`[ "${names}" -le 1 ] || exit 1`,
		`if [ "${types}" -eq 0 ] || [ "${names}" -eq 0 ]; then`,
		`echo "::error title=Audit publish::the tool outputs hold an entry outside the nine tool outputs or one that is no regular file: see runbook step 11"`,
		`mkdir "${RUNNER_TEMP}/tools"`,
		`tar -C "${RUNNER_TEMP}/tools" --no-same-owner --no-same-permissions -xf "${RUNNER_TEMP}/tools.tar"`,
		`rm -f "${RUNNER_TEMP}/tools.tar" "${RUNNER_TEMP}/tools.types" "${RUNNER_TEMP}/tools.names"`,
	} {
		if !strings.Contains(decrypt, want) {
			t.Errorf("%s's %q step holds no %q line: the tool outputs are decrypted under RUNNER_TEMP, validated (regular files only, one of the nine tool outputs or binary-vulnerabilities/<name>.json, no .., no absolute path) and unpacked into ${RUNNER_TEMP}/tools (issue #1044, decision B0a)", auditWorkflow, strings.TrimPrefix(decryptHead, "      - name: "), want)
		}
	}

	for _, pair := range [][2]string{
		{`tar -tvf "${RUNNER_TEMP}/tools.tar"`, `tar -C "${RUNNER_TEMP}/tools" --no-same-owner --no-same-permissions -xf "${RUNNER_TEMP}/tools.tar"`},
		{`tar -tf "${RUNNER_TEMP}/tools.tar"`, `tar -C "${RUNNER_TEMP}/tools" --no-same-owner --no-same-permissions -xf "${RUNNER_TEMP}/tools.tar"`},
		{`grep -Ev '`, `tar -C "${RUNNER_TEMP}/tools" --no-same-owner --no-same-permissions -xf "${RUNNER_TEMP}/tools.tar"`},
	} {
		before := strings.Index(decrypt, pair[0])
		after := strings.Index(decrypt, pair[1])
		if before < 0 || after < 0 || before > after {
			t.Errorf("%s's %q step has %q at %d and %q at %d: want the archive's members validated before it is unpacked (issue #1044, decision B0a)", auditWorkflow, strings.TrimPrefix(decryptHead, "      - name: "), pair[0], before, pair[1], after)
		}
	}

	for _, inv := range auditPublishInvocations(document) {
		if inv.sub != "image" && inv.sub != "publish" {
			continue
		}

		tools := ""

		for i := 0; i+1 < len(inv.words); i += 2 {
			if inv.words[i] == "-tools" {
				tools = inv.words[i+1]
			}
		}

		if tools != `"${RUNNER_TEMP}/tools"` {
			t.Errorf("%s line %d: the %s subcommand's -tools is %q, want %q: both the image and the publish runs read the decrypted tool outputs (issue #1044, decision B0a)\n  %s",
				auditWorkflow, inv.line, inv.sub, tools, `"${RUNNER_TEMP}/tools"`, inv.source)
		}
	}

	decryptRawStart := auditStepStart(raw, decryptHead)
	imageStart := auditStepStart(raw, "      - name: Check the image digest and its release")
	appStart := auditStepStart(raw, "      - name: Mint the audit App's token")

	if imageStart < 0 {
		t.Fatalf("%s's publish job holds no image check step: it runs the image subcommand with -tools before the App's write token is minted (issue #1044, decision B8)", auditWorkflow)
	}

	if appStart < 0 {
		t.Fatalf("%s's publish job holds no App token step: it mints the audit App's token after the tool check (issue #1044, decision B8)", auditWorkflow)
	}

	if decryptRawStart >= imageStart || imageStart >= appStart {
		t.Errorf("%s's publish job orders its tool steps as Decrypt the tool outputs at line %d, the image check at line %d and the App token at line %d, want the decrypt before the image check and the image check before the App's token: a result the tool outputs refuse has no write token minted (issue #1044, decision B8)",
			auditWorkflow, decryptRawStart+1, imageStart+1, appStart+1)
	}
}

// auditMinimalEnv returns the environment the bash and tar commands of the
// decrypt checks run with: PATH to find the tools, a C locale for their output
// and RUNNER_TEMP when the script reads it. Nothing else from the test process
// reaches a script whose lines come from the workflow and whose output is
// printed on failure.
func auditMinimalEnv(runnerTemp string) []string {
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"LC_ALL=C",
	}

	if runnerTemp != "" {
		env = append(env, "RUNNER_TEMP="+runnerTemp)
	}

	return env
}

// auditSkipWithoutGNUTarAndGNUGrep skips the calling test when the tar or grep
// on PATH is not GNU: the decrypt steps' member checks depend on GNU tar's
// -tvf type column and on GNU grep's exit 2 for an unreadable operand, so
// another implementation proves nothing about them.
func auditSkipWithoutGNUTarAndGNUGrep(t *testing.T) {
	t.Helper()

	tarVersion := exec.CommandContext(t.Context(), "tar", "--version")
	tarVersion.Env = auditMinimalEnv("")

	version, err := tarVersion.CombinedOutput()
	if err != nil || !strings.Contains(string(version), "GNU tar") {
		t.Skipf("GNU tar is not available: tar --version = %q, %v", version, err)
	}

	grepVersion := exec.CommandContext(t.Context(), "grep", "--version")
	grepVersion.Env = auditMinimalEnv("")

	version, err = grepVersion.CombinedOutput()
	if err != nil || !strings.Contains(string(version), "GNU grep") {
		t.Skipf("GNU grep is not available: grep --version = %q, %v", version, err)
	}
}

// auditDecryptCheckLines returns the shipped decrypt step's check lines, from
// its first tar listing line through the fi of the ::error check, with the
// step's run indentation removed. The age decrypt and the sudo lines are
// outside the block; the caller supplies the archive they would have made.
func auditDecryptCheckLines(t *testing.T, head, listing string) []string {
	t.Helper()

	lines := strings.Split(string(readRepositoryFile(t, auditWorkflow)), "\n")
	start := auditStepStart(lines, head)
	if start < 0 {
		t.Fatalf("%s holds no %q step: the step is the one this check runs", auditWorkflow, strings.TrimPrefix(head, "      - name: "))
	}

	step := lines[start+1 : auditStepEnd(lines, start)]

	const indent = "          "

	var out []string

	found := false

	for _, line := range step {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		if !found {
			if trimmed != listing {
				continue
			}

			found = true
		}

		if !strings.HasPrefix(line, indent) {
			t.Fatalf("%s's %q step holds %q outside its run body's indentation: the check lines run from the step's own script", auditWorkflow, strings.TrimPrefix(head, "      - name: "), line)
		}

		text := line[len(indent):]
		out = append(out, text)

		if text == "fi" {
			return out
		}
	}

	if !found {
		t.Fatalf("%s's %q step holds no %q line: the check lines start at the archive's tar listing", auditWorkflow, strings.TrimPrefix(head, "      - name: "), listing)
	}

	t.Fatalf("%s's %q step holds no fi closing its ::error check: the check block ends at its fi", auditWorkflow, strings.TrimPrefix(head, "      - name: "))

	return nil
}

// auditTarMember is one member of a forged archive: a regular file, a
// directory, or a link. typeflag 0 means a regular file.
type auditTarMember struct {
	name     string
	typeflag byte
	linkname string
	content  string
}

// auditForgeTar writes a GNU-format tar archive holding members to path with
// Go's archive/tar: the decrypt checks' test bytes are built, never taken from
// a real run.
func auditForgeTar(t *testing.T, path string, members []auditTarMember) {
	t.Helper()

	var buf bytes.Buffer

	tw := tar.NewWriter(&buf)

	for _, m := range members {
		typeflag := m.typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}

		hdr := &tar.Header{
			Name:     m.name,
			Mode:     0o644,
			Typeflag: typeflag,
			Linkname: m.linkname,
			Format:   tar.FormatGNU,
		}

		switch typeflag {
		case tar.TypeDir:
			hdr.Mode = 0o755
		case tar.TypeReg:
			hdr.Size = int64(len(m.content))
		}

		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("write the header of archive member %q: %v", m.name, err)
		}

		if typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(m.content)); err != nil {
				t.Fatalf("write the content of archive member %q: %v", m.name, err)
			}
		}
	}

	if err := tw.Close(); err != nil {
		t.Fatalf("close the forged archive %s: %v", path, err)
	}

	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("write the forged archive %s: %v", path, err)
	}
}

// auditRunCheckScript runs script with bash from a working directory other
// than RUNNER_TEMP, with RUNNER_TEMP set to runnerTemp, and returns its exit
// code and combined output.
func auditRunCheckScript(t *testing.T, script, runnerTemp string) (int, string) {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "bash", "-c", script)
	cmd.Dir = t.TempDir()
	cmd.Env = auditMinimalEnv(runnerTemp)

	out, err := cmd.CombinedOutput()
	if err == nil {
		return 0, string(out)
	}

	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("run the check script: %v\n%s", err, out)
	}

	return exitErr.ExitCode(), string(out)
}

// TestScheduledSecurityAuditWorkflowChecksTheToolOutputsMembers runs the
// shipped publish job's decrypt member check over forged archives (issue
// #1044): regular tool outputs pass, an empty archive passes, and a directory,
// symlink, hard link, escaping name or unknown name each fail with the ::error
// line before anything is unpacked. An unreadable type listing fails without
// the ::error line: a grep error is a tool error, never "no bad member".
func TestScheduledSecurityAuditWorkflowChecksTheToolOutputsMembers(t *testing.T) {
	t.Parallel()

	auditSkipWithoutGNUTarAndGNUGrep(t)

	const (
		heading     = "      - name: Decrypt the tool outputs"
		typeListing = `tar -tvf "${RUNNER_TEMP}/tools.tar" > "${RUNNER_TEMP}/tools.types"`
		errorLine   = `::error title=Audit publish::the tool outputs hold an entry outside the nine tool outputs or one that is no regular file: see runbook step 11`
	)

	checkLines := auditDecryptCheckLines(t, heading, typeListing)

	regular := []auditTarMember{
		{name: "workflows/zizmor.json", content: "{}\n"},
		{name: "image-scan/image.json", content: "{}\n"},
		{name: "binary-vulnerabilities/a.json", content: "{}\n"},
	}

	cases := []struct {
		name              string
		members           []auditTarMember
		unreadableListing bool
		wantExit          int
		wantError         string
	}{
		{name: "regular tool files", members: regular, wantExit: 0},
		{name: "an empty archive", wantExit: 0},
		{name: "a directory member", members: []auditTarMember{regular[0], {name: "workflows/", typeflag: tar.TypeDir}}, wantExit: 1, wantError: errorLine},
		{name: "a symlink member", members: []auditTarMember{regular[0], {name: "gitleaks/history.json", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"}}, wantExit: 1, wantError: errorLine},
		{name: "a hard link member", members: []auditTarMember{regular[0], {name: "gitleaks/history.json", typeflag: tar.TypeLink, linkname: regular[0].name}}, wantExit: 1, wantError: errorLine},
		{name: "a member escaping the archive", members: []auditTarMember{{name: "../escape.json", content: "{}\n"}}, wantExit: 1, wantError: errorLine},
		{name: "a name not in the nine", members: []auditTarMember{{name: "results/extra.json", content: "{}\n"}}, wantExit: 1, wantError: errorLine},
		{name: "an unreadable type listing", members: regular, unreadableListing: true, wantExit: 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			runnerTemp := t.TempDir()
			auditForgeTar(t, filepath.Join(runnerTemp, "tools.tar"), tc.members)

			lines := slices.Clone(checkLines)

			if tc.unreadableListing {
				if err := os.Mkdir(filepath.Join(runnerTemp, "tools.types"), 0o700); err != nil {
					t.Fatalf("create the unreadable listing directory: %v", err)
				}

				kept := make([]string, 0, len(lines))
				for _, line := range lines {
					if line != typeListing {
						kept = append(kept, line)
					}
				}

				lines = kept
			}

			script := "set -euo pipefail\n" + strings.Join(lines, "\n") + "\n"
			code, out := auditRunCheckScript(t, script, runnerTemp)

			if code != tc.wantExit {
				t.Fatalf("the tool outputs' decrypt check exited %d, want %d\n%s", code, tc.wantExit, out)
			}

			if tc.wantError == "" {
				if strings.Contains(out, "::error") {
					t.Errorf("the tool outputs' decrypt check printed an ::error line\n%s", out)
				}

				return
			}

			if !strings.Contains(out, tc.wantError) {
				t.Errorf("the tool outputs' decrypt check printed no %q\n%s", tc.wantError, out)
			}
		})
	}
}

// TestScheduledSecurityAuditWorkflowPinsTheChecksResultsDecryptCheck pins the
// model job's decrypt step before root unpacks the archive (issue #1044's
// re-review): each of the three member checks keeps its own grep status, with
// no cut or pipe, so a grep error fails the step instead of reading as no bad
// member, and any bad member prints the step's ::error line.
func TestScheduledSecurityAuditWorkflowPinsTheChecksResultsDecryptCheck(t *testing.T) {
	t.Parallel()

	lines := auditCodeLines(auditJobLines(t, "model"))

	heading := "      - name: Decrypt the checks' results into the audit directory"

	start := auditStepStart(lines, heading)
	if start < 0 {
		t.Fatalf("%s's model job holds no %q step: the model job decrypts the checks' results before root unpacks them (issue #1044)", auditWorkflow, strings.TrimPrefix(heading, "      - name: "))
	}

	step := lines[start+1 : auditStepEnd(lines, start)]
	joined := strings.Join(step, "\n")

	for _, want := range []string{
		`tar -tvf "${RUNNER_TEMP}/checks.tar" > "${RUNNER_TEMP}/checks.types"`,
		`tar -tf "${RUNNER_TEMP}/checks.tar" > "${RUNNER_TEMP}/checks.names"`,
		`types=0`,
		`grep -v '^[-d]' "${RUNNER_TEMP}/checks.types" > /dev/null || types=$?`,
		`[ "${types}" -le 1 ] || exit 1`,
		`paths=0`,
		`grep -v '^results/' "${RUNNER_TEMP}/checks.names" > /dev/null || paths=$?`,
		`[ "${paths}" -le 1 ] || exit 1`,
		`parents=0`,
		`grep -E '(^|/)\.\.(/|$)' "${RUNNER_TEMP}/checks.names" > /dev/null || parents=$?`,
		`[ "${parents}" -le 1 ] || exit 1`,
		`if [ "${types}" -eq 0 ] || [ "${paths}" -eq 0 ] || [ "${parents}" -eq 0 ]; then`,
		`echo "::error title=Audit model::the checks' results hold an entry outside results/ or one that is no file or directory: see runbook step 11"`,
		`/usr/bin/sudo /usr/bin/tar -C /srv/audit/checks --no-same-owner --no-same-permissions -xf "${RUNNER_TEMP}/checks.tar"`,
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("%s's %q step holds no %q line: the checks' archive's member checks capture each grep status without cut or a pipe, and refuse a bad member before root unpacks it (issue #1044)", auditWorkflow, strings.TrimPrefix(heading, "      - name: "), want)
		}
	}

	for _, bad := range []string{
		`cut -c1 "${RUNNER_TEMP}/checks.types"`,
		`grep -v '^[-d]$'`,
	} {
		if strings.Contains(joined, bad) {
			t.Errorf("%s's %q step holds %q: a cut in a pipe turns a failing cut into grep's status and a grep error into no bad member; the type leg is grep -v '^[-d]' without cut or a pipe (issue #1044)", auditWorkflow, strings.TrimPrefix(heading, "      - name: "), bad)
		}
	}
}

// TestScheduledSecurityAuditWorkflowChecksTheChecksResultsMembers runs the
// shipped model job's decrypt check lines over forged archives (issue #1044's
// re-review): directories and regular files under results/ pass, an empty
// archive passes, and a symlink, hard link, a name outside results/ or a path
// holding a .. element each fail with the ::error line. An unreadable type
// listing fails without the ::error line, since a grep error is a tool error,
// never no bad member, and this archive is unpacked as root.
func TestScheduledSecurityAuditWorkflowChecksTheChecksResultsMembers(t *testing.T) {
	t.Parallel()

	auditSkipWithoutGNUTarAndGNUGrep(t)

	const (
		heading     = "      - name: Decrypt the checks' results into the audit directory"
		typeListing = `tar -tvf "${RUNNER_TEMP}/checks.tar" > "${RUNNER_TEMP}/checks.types"`
		errorLine   = `::error title=Audit model::the checks' results hold an entry outside results/ or one that is no file or directory: see runbook step 11`
	)

	checkLines := auditDecryptCheckLines(t, heading, typeListing)

	regular := []auditTarMember{
		{name: "results/report.md", content: "# audit\n"},
		{name: "results/checks.json", content: "{}\n"},
	}

	cases := []struct {
		name              string
		members           []auditTarMember
		unreadableListing bool
		wantExit          int
		wantError         string
	}{
		{name: "regular files under results", members: regular, wantExit: 0},
		{name: "a directory under results", members: []auditTarMember{regular[0], {name: "results/sub/", typeflag: tar.TypeDir}}, wantExit: 0},
		{name: "an empty archive", wantExit: 0},
		{name: "a symlink member", members: []auditTarMember{regular[0], {name: "results/link", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"}}, wantExit: 1, wantError: errorLine},
		{name: "a hard link member", members: []auditTarMember{regular[0], {name: "results/hard", typeflag: tar.TypeLink, linkname: regular[0].name}}, wantExit: 1, wantError: errorLine},
		{name: "a name outside results", members: []auditTarMember{{name: "outside.json", content: "{}\n"}}, wantExit: 1, wantError: errorLine},
		{name: "a path with a .. element", members: []auditTarMember{{name: "results/../escape.json", content: "{}\n"}}, wantExit: 1, wantError: errorLine},
		{name: "an unreadable type listing", members: regular, unreadableListing: true, wantExit: 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			runnerTemp := t.TempDir()
			auditForgeTar(t, filepath.Join(runnerTemp, "checks.tar"), tc.members)

			lines := slices.Clone(checkLines)

			if tc.unreadableListing {
				if err := os.Mkdir(filepath.Join(runnerTemp, "checks.types"), 0o700); err != nil {
					t.Fatalf("create the unreadable listing directory: %v", err)
				}

				kept := make([]string, 0, len(lines))
				for _, line := range lines {
					if line != typeListing {
						kept = append(kept, line)
					}
				}

				lines = kept
			}

			script := "set -euo pipefail\n" + strings.Join(lines, "\n") + "\n"
			code, out := auditRunCheckScript(t, script, runnerTemp)

			if code != tc.wantExit {
				t.Fatalf("the checks' results decrypt check exited %d, want %d\n%s", code, tc.wantExit, out)
			}

			if tc.wantError == "" {
				if strings.Contains(out, "::error") {
					t.Errorf("the checks' results decrypt check printed an ::error line\n%s", out)
				}

				return
			}

			if !strings.Contains(out, tc.wantError) {
				t.Errorf("the checks' results decrypt check printed no %q\n%s", tc.wantError, out)
			}
		})
	}
}

// auditStepByName returns the step of a job named name, failing when the job
// holds none: a case that reads a step by its name cannot pass over its
// absence.
func auditStepByName(t *testing.T, steps []auditJobStep, name string) auditJobStep {
	t.Helper()

	for _, step := range steps {
		if step.name == name {
			return step
		}
	}

	t.Fatalf("%s's model job holds no step %q: the step is the one this check pins (issue #1071)", auditWorkflow, name)

	return auditJobStep{}
}

// auditStepRunLines returns the script lines of a step's run: | block, comments
// aside: a comment names no command, and the YAML keys around the block name no
// command either.
func auditStepRunLines(step auditJobStep) []string {
	start := -1
	runIndent := 0

	for i, line := range step.lines {
		if strings.TrimSpace(line) != "run: |" {
			continue
		}

		start = i
		runIndent = len(line) - len(strings.TrimLeft(line, " \t"))

		break
	}

	if start < 0 {
		return nil
	}

	var lines []string

	for _, line := range step.lines[start+1:] {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		if len(line)-len(strings.TrimLeft(line, " \t")) <= runIndent {
			break
		}

		if strings.HasPrefix(trimmed, "#") {
			continue
		}

		lines = append(lines, line)
	}

	return lines
}

// auditStepID returns the id: a step declares, or "" when it declares none.
func auditStepID(step auditJobStep) string {
	for _, line := range step.lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}

		if id, ok := strings.CutPrefix(trimmed, "id:"); ok {
			return strings.TrimSpace(id)
		}
	}

	return ""
}

// auditBalancedCommandSubstitution returns the body of the command
// substitution whose ( is just before start, and the index after its matching
// ), skipping single- and double-quoted text as the shell does.
func auditBalancedCommandSubstitution(s string, start int) (string, int, bool) {
	depth := 0

	for i := start; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return s[start:i], i + 1, true
			}

			depth--
		case '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				return "", len(s), false
			}

			i += j + 1
		case '"':
			i++
			for i < len(s) && s[i] != '"' {
				if s[i] == '\\' && i+1 < len(s) {
					i++
				}

				i++
			}
		}
	}

	return "", len(s), false
}

// auditStripLiteralShellText returns line with literal single- and
// double-quoted text dropped and every command substitution, $(...) or the
// backticked form, kept between command separators: a word in a quoted
// message is no command, while a grep or id inside a substitution is one.
func auditStripLiteralShellText(line string) string {
	var out strings.Builder

	for i := 0; i < len(line); {
		switch line[i] {
		case '\'':
			j := strings.IndexByte(line[i+1:], '\'')
			if j < 0 {
				return out.String()
			}

			i += j + 2
		case '"':
			if j := strings.IndexByte(line[i+1:], '"'); j >= 0 {
				content := line[i+1 : i+1+j]
				if auditSimpleQuotedWord(content) {
					out.WriteString(content)
					i += j + 2

					continue
				}
			}

			i++
			for i < len(line) && line[i] != '"' {
				if line[i] == '\\' && i+1 < len(line) {
					i += 2

					continue
				}

				if line[i] == '$' && i+1 < len(line) && line[i+1] == '(' {
					if sub, next, ok := auditBalancedCommandSubstitution(line, i+2); ok {
						out.WriteString(" ; " + auditStripLiteralShellText(sub) + " ; ")
						i = next

						continue
					}
				}

				if line[i] == '`' {
					if j := strings.IndexByte(line[i+1:], '`'); j >= 0 {
						out.WriteString(" ; " + auditStripLiteralShellText(line[i+1:i+1+j]) + " ; ")
						i += j + 2

						continue
					}
				}

				i++
			}

			if i < len(line) {
				i++
			}
		case '\\':
			if i+1 < len(line) {
				out.WriteByte(line[i+1])
				i += 2
			} else {
				i++
			}
		case '`':
			if j := strings.IndexByte(line[i+1:], '`'); j >= 0 {
				out.WriteString(" ; " + auditStripLiteralShellText(line[i+1:i+1+j]) + " ; ")
				i += j + 2

				continue
			}

			out.WriteByte(line[i])
			i++
		case '$':
			if i+1 < len(line) && line[i+1] == '(' {
				if sub, next, ok := auditBalancedCommandSubstitution(line, i+2); ok {
					out.WriteString(" ; " + auditStripLiteralShellText(sub) + " ; ")
					i = next

					continue
				}
			}

			if i+1 < len(line) && line[i+1] == '\'' {
				i += 2
				for i < len(line) {
					if line[i] == '\\' && i+1 < len(line) {
						i += 2

						continue
					}

					if line[i] == '\'' {
						i++

						break
					}

					i++
				}

				continue
			}

			out.WriteByte(line[i])
			i++
		default:
			out.WriteByte(line[i])
			i++
		}
	}

	return out.String()
}

// auditSimpleQuotedWord reports whether a double-quoted string's content is a
// single shell word a command can be named by, so "sudo" counts as the command
// sudo while "an error naming sudo" stays literal text: no blank, no shell
// separator or expansion, no quote and no backslash.
func auditSimpleQuotedWord(content string) bool {
	if content == "" {
		return false
	}

	for _, r := range content {
		if unicode.IsSpace(r) || strings.ContainsRune(";|&()<>$`'\"\\", r) {
			return false
		}
	}

	return true
}

// auditShellCommandUses returns the words of line that run one of tools as a
// command word: the first word of a command or of a command substitution, the
// word after sudo, xargs, env, nice, timeout or a shell keyword, and a
// double-quoted command word or a backtick substitution outside double quotes.
// Quoted text that is no command substitution and no simple command word is
// dropped first, so an error message naming sudo is no use of it.
func auditShellCommandUses(line string, tools []string) []string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return nil
	}

	processed := auditStripLiteralShellText(trimmed)

	var uses []string

	commandStart := true
	skipOptions := false
	skipAssignments := false
	skipNext := false
	wrapper := ""
	timeoutDuration := false

	optionTakesValue := func(word string) bool {
		switch wrapper {
		case "env":
			return slices.Contains([]string{"-u", "--unset", "-C", "--chdir", "-S", "--split-string"}, word)
		case "nice":
			return slices.Contains([]string{"-n", "--adjustment"}, word)
		case "timeout":
			return slices.Contains([]string{"-k", "--kill-after", "-s", "--signal"}, word)
		case "sudo":
			return slices.Contains([]string{"-u", "-g", "-C", "-D", "-h", "-p", "-r", "-t", "-T", "-U", "-R", "--user", "--group"}, word)
		default:
			return false
		}
	}

	for i := 0; i < len(processed); {
		c := processed[i]
		if unicode.IsSpace(rune(c)) {
			i++

			continue
		}

		if strings.ContainsRune(";|&()<>", rune(c)) {
			commandStart = true
			skipOptions = false
			skipAssignments = false
			skipNext = false
			wrapper = ""
			timeoutDuration = false
			i++

			continue
		}

		start := i
		for i < len(processed) && !unicode.IsSpace(rune(processed[i])) && !strings.ContainsRune(";|&()<>", rune(processed[i])) {
			i++
		}

		word := processed[start:i]
		if skipNext {
			skipNext = false

			continue
		}

		if !commandStart {
			continue
		}

		if timeoutDuration {
			if strings.HasPrefix(word, "-") {
				if optionTakesValue(word) {
					skipNext = true
				}

				continue
			}

			timeoutDuration = false

			continue
		}

		if skipAssignments && auditGoModGoAssignment.MatchString(word) {
			continue
		}

		if skipOptions && strings.HasPrefix(word, "-") {
			if optionTakesValue(word) {
				skipNext = true
			}

			continue
		}

		skipOptions = false
		skipAssignments = false

		if auditGoModGoAssignment.MatchString(word) {
			continue
		}

		if slices.Contains(tools, word) {
			uses = append(uses, word)
		}

		is := func(name string) bool {
			return word == name || word == "/usr/bin/"+name || strings.HasSuffix(word, "/"+name)
		}

		switch {
		case is("sudo"):
			commandStart = true
			skipOptions = true
			wrapper = "sudo"
		case is("xargs"):
			commandStart = true
			skipOptions = true
			wrapper = "xargs"
		case is("env"):
			commandStart = true
			skipOptions = true
			skipAssignments = true
			wrapper = "env"
		case is("nice"):
			commandStart = true
			skipOptions = true
			wrapper = "nice"
		case is("timeout"):
			commandStart = true
			skipOptions = true
			timeoutDuration = true
			wrapper = "timeout"
		case slices.Contains(tools, word):
			commandStart = false
			wrapper = ""
		case word == "if" || word == "then" || word == "elif" || word == "else" || word == "do" || word == "while" || word == "until" || word == "!" || word == "time" || word == "{":
			commandStart = true
			wrapper = ""
		default:
			commandStart = false
			wrapper = ""
		}
	}

	return uses
}

// auditScriptRunsWord reports whether the script lines run word as a command
// word, at a command position or after sudo.
func auditScriptRunsWord(lines []string, word string) bool {
	for _, line := range lines {
		if slices.Contains(auditShellCommandUses(line, []string{word}), word) {
			return true
		}
	}

	return false
}

// auditCommandsAfterSudo returns the command words line runs under sudo, for
// each sudo word after the options it carries and their arguments (sudo -n
// true runs true, sudo -u root true runs true): the absolute-command rule reads
// every command a modelled step places under root.
func auditCommandsAfterSudo(line string) []string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return nil
	}

	processed := auditStripLiteralShellText(trimmed)

	var commands []string

	afterSudo := false
	skipNext := false

	for i := 0; i < len(processed); {
		c := processed[i]
		if unicode.IsSpace(rune(c)) {
			i++

			continue
		}

		if strings.ContainsRune(";|&()<>", rune(c)) {
			afterSudo = false
			skipNext = false
			i++

			continue
		}

		start := i
		for i < len(processed) && !unicode.IsSpace(rune(processed[i])) && !strings.ContainsRune(";|&()<>", rune(processed[i])) {
			i++
		}

		word := processed[start:i]
		if skipNext {
			skipNext = false

			continue
		}

		if afterSudo {
			if strings.HasPrefix(word, "--") {
				if !strings.Contains(word, "=") && slices.Contains([]string{"--user", "--group", "--close-from", "--chdir", "--host", "--prompt", "--role", "--type", "--command-timeout", "--other-user", "--chroot"}, word) {
					skipNext = true
				}

				continue
			}

			if strings.HasPrefix(word, "-") && word != "-" {
				letters := word[1:]
				for j := 0; j < len(letters); j++ {
					if strings.ContainsRune("ugCDhprtTUR", rune(letters[j])) {
						if j == len(letters)-1 {
							skipNext = true
						}

						break
					}
				}

				continue
			}

			commands = append(commands, word)
			afterSudo = false

			continue
		}

		if word == "sudo" || word == "/usr/bin/sudo" || strings.HasSuffix(word, "/sudo") {
			afterSudo = true
		}
	}

	return commands
}

// TestAuditShellCommandUses pins the word scanner the model job's tests read:
// a double-quoted command word counts as a command while a double-quoted
// literal argument stays text, a backtick substitution outside double quotes
// is scanned, and xargs' command is scanned after its options belong to xargs.
func TestAuditShellCommandUses(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		line  string
		tools []string
		want  []string
	}{
		{name: "a plain command", line: "sudo true", tools: []string{"sudo"}, want: []string{"sudo"}},
		{name: "a command under sudo", line: "/usr/bin/sudo grep x", tools: []string{"grep"}, want: []string{"grep"}},
		{name: "a sudo option before its command", line: "/usr/bin/sudo -n grep x", tools: []string{"grep"}, want: []string{"grep"}},
		{name: "a double-quoted command word", line: `"sudo" true`, tools: []string{"sudo"}, want: []string{"sudo"}},
		{name: "a double-quoted literal argument", line: `echo "sudo"`, tools: []string{"sudo"}},
		{name: "a double-quoted literal with an operator", line: `echo "hi; sudo true"`, tools: []string{"sudo"}},
		{name: "a command substitution", line: `echo "$(grep x)"`, tools: []string{"grep"}, want: []string{"grep"}},
		{name: "a backtick substitution outside double quotes", line: "echo `sudo true`", tools: []string{"sudo"}, want: []string{"sudo"}},
		{name: "a backtick substitution inside double quotes", line: `echo "` + "`sudo true`" + `"`, tools: []string{"sudo"}, want: []string{"sudo"}},
		{name: "a command after xargs", line: "find . | xargs grep x", tools: []string{"grep"}, want: []string{"grep"}},
		{name: "a command after xargs with an option", line: "find . | xargs -0 grep x", tools: []string{"grep"}, want: []string{"grep"}},
		{name: "a command after env", line: "env grep x", tools: []string{"grep"}, want: []string{"grep"}},
		{name: "a command after env with an assignment", line: "/usr/bin/env FOO=1 grep x", tools: []string{"grep"}, want: []string{"grep"}},
		{name: "a command after nice", line: "nice grep x", tools: []string{"grep"}, want: []string{"grep"}},
		{name: "a command after nice with an option value", line: "nice -n 10 grep x", tools: []string{"grep"}, want: []string{"grep"}},
		{name: "a command after timeout", line: "timeout 5 grep x", tools: []string{"grep"}, want: []string{"grep"}},
		{name: "a command after timeout with its options", line: "timeout -k 5 10 grep x", tools: []string{"grep"}, want: []string{"grep"}},
		{name: "a command after a shell keyword", line: "if grep x; then true; fi", tools: []string{"grep"}, want: []string{"grep"}},
		{name: "a command after a separator", line: "true; grep x", tools: []string{"grep"}, want: []string{"grep"}},
		{name: "a comment line", line: "# sudo true", tools: []string{"sudo"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := auditShellCommandUses(tc.line, tc.tools)
			if !slices.Equal(got, tc.want) {
				t.Errorf("auditShellCommandUses(%q, %q) = %q, want %q", tc.line, tc.tools, got, tc.want)
			}
		})
	}
}

// TestAuditCommandsAfterSudo pins the scanner the model job's absolute-command
// test reads: a sudo option that takes a value skips that value so it is never
// read as the command sudo runs, and a bare option skips itself alone.
func TestAuditCommandsAfterSudo(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		line string
		want []string
	}{
		{name: "a command under sudo", line: "/usr/bin/sudo /usr/bin/install -d /x", want: []string{"/usr/bin/install"}},
		{name: "a sudo option before its command", line: "/usr/bin/sudo -n /usr/bin/true", want: []string{"/usr/bin/true"}},
		{name: "a sudo option taking a value", line: "/usr/bin/sudo -u root /usr/bin/true", want: []string{"/usr/bin/true"}},
		{name: "a short sudo option with its value attached", line: "/usr/bin/sudo -uroot true", want: []string{"true"}},
		{name: "a long sudo option taking a value", line: "/usr/bin/sudo --user root /usr/bin/true", want: []string{"/usr/bin/true"}},
		{name: "two sudo options taking values", line: "/usr/bin/sudo -u root -g root /usr/bin/true", want: []string{"/usr/bin/true"}},
		{name: "a command after a separator", line: "/usr/bin/sudo -u root /usr/bin/true; /usr/bin/false", want: []string{"/usr/bin/true"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := auditCommandsAfterSudo(tc.line)
			if !slices.Equal(got, tc.want) {
				t.Errorf("auditCommandsAfterSudo(%q) = %q, want %q", tc.line, got, tc.want)
			}
		})
	}
}

// auditExactTrimmedLine returns the index of the first line whose trimmed
// text is want, or -1.
func auditExactTrimmedLine(lines []string, want string) int {
	for i, line := range lines {
		if strings.TrimSpace(line) == want {
			return i
		}
	}

	return -1
}

// TestScheduledSecurityAuditWorkflowModelJobUsesAbsoluteCommands pins issue
// #1071 part 1 and round 2 part C: the model job's sudo-capable steps call
// sudo, install, chmod, id and grep by their absolute paths in /usr/bin, never
// by a bare word the step's shell resolves through PATH; every command run
// under /usr/bin/sudo is an absolute path, with dpkg, apparmor_parser, tar,
// systemctl, rm and true among them; the hardening step's external commands
// (sudo, systemctl, rm, stat, sha256sum, cut and true) are absolute; and the
// copy step calls cp as /usr/bin/cp.
func TestScheduledSecurityAuditWorkflowModelJobUsesAbsoluteCommands(t *testing.T) {
	t.Parallel()

	steps := auditJobSteps(auditJobLines(t, "model"))
	bare := []string{"sudo", "install", "chmod", "id", "grep"}

	for _, step := range steps {
		for _, line := range auditStepRunLines(step) {
			for _, use := range auditShellCommandUses(line, bare) {
				t.Errorf("%s's model job step %q runs %s by its bare word (%q): want /usr/bin/%s, the absolute path no PATH lookup can stand another program in for (issue #1071, ADR 0040)",
					auditWorkflow, step.name, use, strings.TrimSpace(line), use)
			}

			for _, command := range auditCommandsAfterSudo(line) {
				if !strings.HasPrefix(command, "/") {
					t.Errorf("%s's model job step %q runs %s under /usr/bin/sudo (%q): want an absolute path, so no PATH lookup can stand another program in for it (issue #1071, ADR 0040)",
						auditWorkflow, step.name, command, strings.TrimSpace(line))
				}
			}
		}
	}

	wrapper := auditStepByName(t, steps, "Build and install the audit's command wrapper")
	wrapperLines := auditStepRunLines(wrapper)

	// sudo by its path, and install, chmod and id by GNU's (issue #577).
	for command, want := range map[string]string{
		"sudo": "/usr/bin/sudo", "install": "/usr/bin/gnuinstall", "chmod": "/usr/bin/gnuchmod", "id": "/usr/bin/gnuid",
	} {
		if !auditScriptRunsWord(wrapperLines, want) {
			t.Errorf("%s's model job step %q never runs %s: the wrapper build step must call %s by its absolute path, so no directory the runner's user can write stands another program in for it (issue #1071, ADR 0040)",
				auditWorkflow, wrapper.name, want, command)
		}
	}

	for _, name := range []string{"Read the Claude Code pin", "Decrypt the checks' results into the audit directory"} {
		step := auditStepByName(t, steps, name)
		if !auditScriptRunsWord(auditStepRunLines(step), "/usr/bin/grep") {
			t.Errorf("%s's model job step %q never runs /usr/bin/grep: the step must call grep by its absolute path, never a bare grep the shell resolves through PATH (issue #1071, ADR 0040)",
				auditWorkflow, name)
		}
	}

	// The exact spellings the model job's commands take by their paths: each
	// command the model job runs under sudo, stat and cp.
	absolute := []struct {
		step     string
		commands []string
	}{
		{step: "Install the pinned tools", commands: []string{"/usr/bin/dpkg"}},
		{step: "Load the AppArmor profile for bubblewrap", commands: []string{"/usr/sbin/apparmor_parser"}},
		{step: "Decrypt the checks' results into the audit directory", commands: []string{"/usr/bin/tar"}},
		// The coreutils by GNU's paths (issue #577).
		{step: "Copy the checkout into the audit directory", commands: []string{"/usr/bin/gnucp"}},
		{
			step: "Stop Docker and remove the runner user's sudo rule",
			commands: []string{
				"/usr/bin/sudo", "/usr/bin/systemctl", "/usr/bin/gnurm", "/usr/bin/gnustat", "/usr/bin/gnusha256sum", "/usr/bin/gnucut", "/usr/bin/gnutrue",
			},
		},
	}

	for _, tc := range absolute {
		step := auditStepByName(t, steps, tc.step)
		lines := auditStepRunLines(step)

		for _, command := range tc.commands {
			if !auditScriptRunsWord(lines, command) {
				t.Errorf("%s's model job step %q never runs %s: the step must call it by that absolute path, never a bare word the shell resolves through PATH (issue #1071, ADR 0040)",
					auditWorkflow, tc.step, command)
			}
		}
	}

	// Every external command of the hardening step is absolute: these are the
	// commands it runs, the shell builtins echo, printf, [, exit and set aside.
	hardening := auditStepByName(t, steps, "Stop Docker and remove the runner user's sudo rule")
	hardeningLines := auditStepRunLines(hardening)
	hardeningBare := []string{"sudo", "systemctl", "rm", "stat", "sha256sum", "cut", "true"}

	for _, line := range hardeningLines {
		for _, use := range auditShellCommandUses(line, hardeningBare) {
			t.Errorf("%s's model job hardening step %q runs %s by its bare word (%q): want its absolute path, so no PATH lookup can stand another program in for it (issue #1071, ADR 0040)",
				auditWorkflow, hardening.name, use, strings.TrimSpace(line))
		}
	}

	copyStep := auditStepByName(t, steps, "Copy the checkout into the audit directory")
	for _, line := range auditStepRunLines(copyStep) {
		for _, use := range auditShellCommandUses(line, []string{"cp"}) {
			t.Errorf("%s's model job step %q runs %s by its bare word (%q): want /usr/bin/gnucp, the absolute path no PATH lookup can stand another program in for (issue #1071, ADR 0040)",
				auditWorkflow, copyStep.name, use, strings.TrimSpace(line))
		}
	}
}

// TestScheduledSecurityAuditWorkflowModelJobRecordsItsGo pins the second half
// of issue #1071 part 1 and round 2 part B: go stays PATH-resolved (it lives
// in the runner's tool cache, so no patch-specific path is pinned), but the
// wrapper build step that builds with it records what it ran - go env GOROOT
// and go version, both after the module download and both carrying
// GOFLAGS=-mod=readonly GOPROXY=off like every other go command, with no
// exemption - and checks go version against go.mod's go line (the pinned
// toolchain) in a guard before the first go build, failing the run with an
// ::error and exit 1 on a mismatch.
func TestScheduledSecurityAuditWorkflowModelJobRecordsItsGo(t *testing.T) {
	t.Parallel()

	steps := auditJobSteps(auditJobLines(t, "model"))
	wrapper := auditStepByName(t, steps, "Build and install the audit's command wrapper")
	script := auditStepRunLines(wrapper)

	firstBuild := -1

	for i, line := range script {
		if strings.Contains(line, "go build ") {
			firstBuild = i

			break
		}
	}

	if firstBuild < 0 {
		t.Fatalf("%s's model job wrapper build step holds no go build line: the step the check reads builds the wrapper, gate, launcher and artifact check (issue #1071)", auditWorkflow)
	}

	const gorootRecord = `goroot="$(GOFLAGS=-mod=readonly GOPROXY=off go env GOROOT)"`
	gorootAt := auditExactTrimmedLine(script, gorootRecord)

	if gorootAt < 0 {
		t.Errorf("%s's model job wrapper build step holds no %q line: the step that builds with go must record the Go it ran with GOFLAGS=-mod=readonly GOPROXY=off, before its first go build (issue #1071, ADR 0040)", auditWorkflow, gorootRecord)
	} else if gorootAt > firstBuild {
		t.Errorf("%s's model job wrapper build step runs go env GOROOT at line %d of its script, after its first go build at line %d: the Go it ran is recorded before any build (issue #1071, ADR 0040)",
			auditWorkflow, gorootAt+1, firstBuild+1)
	}

	versionPattern := regexp.MustCompile(`^\s*([A-Za-z_][A-Za-z0-9_]*)="\$\(GOFLAGS=-mod=readonly GOPROXY=off go version\)"$`)
	goVersionAt, goVersionVar := -1, ""

	for i, line := range script {
		if strings.Contains(line, "go version -m") {
			continue
		}

		if m := versionPattern.FindStringSubmatch(line); m != nil {
			goVersionAt, goVersionVar = i, m[1]

			break
		}
	}

	if goVersionAt < 0 {
		t.Errorf("%s's model job wrapper build step records no go version in a variable of its own, go_version=\"$(GOFLAGS=-mod=readonly GOPROXY=off go version)\": the step must record the Go it ran with GOFLAGS=-mod=readonly GOPROXY=off and check that version against go.mod's go line before its first go build (issue #1071, ADR 0040)", auditWorkflow)
	} else if goVersionAt > firstBuild {
		t.Errorf("%s's model job wrapper build step runs go version at line %d of its script, after its first go build at line %d: the version is recorded and checked before any build (issue #1071, ADR 0040)",
			auditWorkflow, goVersionAt+1, firstBuild+1)
	}

	modAt, modVar := -1, ""

	for i, line := range script {
		if i >= firstBuild {
			break
		}

		if name, ok := auditGoModReadAssignment(line); ok {
			modAt, modVar = i, name

			break
		}
	}

	if modAt < 0 {
		t.Errorf("%s's model job wrapper build step reads no go.mod go line into a variable before its first go build (for example GOWORK=off go list -m -f '{{.GoVersion}}'): go.mod holds the one Go version the build must check against (issue #1071, ADR 0040)", auditWorkflow)
	}

	if goVersionVar != "" && modVar != "" {
		guard := -1

		for _, block := range auditShellIfBlocks(script) {
			if block.open >= firstBuild {
				continue
			}

			condition := auditIfBlockCondition(block.body)
			if auditComparesVariables(condition, goVersionVar, modVar) {
				guard = block.open

				body := strings.Join(block.body, "\n")
				if !strings.Contains(body, "::error") {
					t.Errorf("%s's model job wrapper build step's go version guard (line %d of its script) holds no ::error: a go that is not go.mod's must fail with a message naming the mismatch (issue #1071, ADR 0040)", auditWorkflow, block.open+1)
				}

				if !auditBlockExitsOne(block.body) {
					t.Errorf("%s's model job wrapper build step's go version guard (line %d of its script) holds no exit 1: a go that is not go.mod's must stop the build rather than only warn (issue #1071, ADR 0040)", auditWorkflow, block.open+1)
				}

				break
			}
		}

		if guard < 0 {
			t.Errorf("%s's model job wrapper build step holds no if block before its first go build comparing %s (go version) with %s (go.mod's go line): the build must fail on a go version other than go.mod's pinned toolchain (issue #1071, ADR 0040)",
				auditWorkflow, goVersionVar, modVar)
		}
	}

	if strings.Contains(strings.Join(script, "\n"), "/opt/hostedtoolcache") {
		t.Errorf("%s's model job wrapper build step pins a patch-specific hostedtoolcache path for go: go stays PATH-resolved from the tool cache, and its version is checked against go.mod's go line instead (issue #1071, ADR 0040)", auditWorkflow)
	}
}

// TestScheduledSecurityAuditWorkflowModelJobRecordsAndChecksToolsDigest pins
// issue #1071 part 2: the step that installs the model job's three tools in
// /srv/audit/tools records their SHA-256 digest as the step output tools-sha256
// after the installs, and the hardening step carries it as AUDIT_TOOLS_SHA256,
// checks it is 64 characters long, computes a fresh digest and compares the two
// after the runner user's sudo rule is gone - the same shape as the bin-sha256
// digest of /srv/audit/bin.
func TestScheduledSecurityAuditWorkflowModelJobRecordsAndChecksToolsDigest(t *testing.T) {
	t.Parallel()

	steps := auditJobSteps(auditJobLines(t, "model"))
	tools := []string{"/srv/audit/tools/age", "/srv/audit/tools/auditrun", "/srv/audit/tools/auditpublish"}

	var toolsStep auditJobStep

	foundToolsStep := false

	for _, step := range steps {
		lines := auditStepRunLines(step)

		installed := 0
		for _, target := range tools {
			for _, line := range lines {
				if strings.Contains(line, target) && strings.Contains(line, "install ") {
					installed++

					break
				}
			}
		}

		if installed == len(tools) {
			toolsStep, foundToolsStep = step, true

			break
		}
	}

	if !foundToolsStep {
		t.Fatalf("%s's model job holds no step installs all of %q: the step that installs /srv/audit/tools records their digest (issue #1071)", auditWorkflow, tools)
	}

	stepID := auditStepID(toolsStep)
	if stepID == "" {
		t.Errorf("%s's model job step %q has no id:, want the id the hardening step reads tools-sha256 from (issue #1071)", auditWorkflow, toolsStep.name)
	}

	const (
		toolsDigest = `tools_sha256="$(/usr/bin/gnusha256sum /srv/audit/tools/age /srv/audit/tools/auditrun /srv/audit/tools/auditpublish | /usr/bin/gnusha256sum | /usr/bin/gnucut -d ' ' -f 1)"`
		toolsRecord = `echo "tools-sha256=${tools_sha256}" >> "${GITHUB_OUTPUT}"`
	)

	script := auditStepRunLines(toolsStep)
	digestAt := auditExactTrimmedLine(script, toolsDigest)
	recordAt := auditExactTrimmedLine(script, toolsRecord)

	if digestAt < 0 {
		t.Errorf("%s's model job step %q holds no %q line: the step records the digest of the three /srv/audit/tools binaries in tools_sha256 before recording it as the step output (issue #1071, ADR 0040)",
			auditWorkflow, toolsStep.name, toolsDigest)
	}

	if recordAt < 0 {
		t.Errorf("%s's model job step %q holds no %q line: the step records the digest of /srv/audit/tools as the step output tools-sha256, as it records bin-sha256 for /srv/audit/bin (issue #1071, ADR 0040)",
			auditWorkflow, toolsStep.name, toolsRecord)
	}

	if digestAt >= 0 && recordAt >= 0 && recordAt < digestAt {
		t.Errorf("%s's model job step %q records tools-sha256 at line %d of its script, before assigning tools_sha256 at line %d: the digest is assigned before it is recorded, so a failing sha256sum fails the step (issue #1071, ADR 0040)",
			auditWorkflow, toolsStep.name, recordAt+1, digestAt+1)
	}

	if digestAt >= 0 {
		for _, target := range tools {
			installAt := -1

			for i, line := range script {
				if strings.Contains(line, target) && strings.Contains(line, "install ") {
					installAt = i

					break
				}
			}

			if installAt >= 0 && digestAt < installAt {
				t.Errorf("%s's model job step %q assigns tools_sha256 at line %d of its script, before installing %s at line %d: the digest covers what the step installed there (issue #1071, ADR 0040)",
					auditWorkflow, toolsStep.name, digestAt+1, target, installAt+1)
			}
		}
	}

	hardening := auditStepByName(t, steps, "Stop Docker and remove the runner user's sudo rule")

	wantEnv := fmt.Sprintf("AUDIT_TOOLS_SHA256: ${{ steps.%s.outputs.tools-sha256 }}", stepID)
	if stepID == "" {
		wantEnv = "AUDIT_TOOLS_SHA256: ${{ steps.<id>.outputs.tools-sha256 }}"
	}

	if auditExactTrimmedLine(hardening.lines, wantEnv) < 0 {
		t.Errorf("%s's model job hardening step holds no %q env line: it reads the tools digest the install step recorded as its step output tools-sha256, as it reads bin-sha256 (issue #1071, ADR 0040)",
			auditWorkflow, wantEnv)
	}

	if auditExactTrimmedLine(hardening.lines, "AUDIT_BIN_SHA256: ${{ steps.wrapper.outputs.bin-sha256 }}") < 0 {
		t.Errorf("%s's model job hardening step holds no %q env line: the bin digest the wrapper step recorded stays pinned beside the tools digest (issue #1071, ADR 0040)",
			auditWorkflow, "AUDIT_BIN_SHA256: ${{ steps.wrapper.outputs.bin-sha256 }}")
	}

	hardeningScript := auditStepRunLines(hardening)

	const (
		toolsLength  = `[ "${#AUDIT_TOOLS_SHA256}" -eq 64 ]`
		toolsCompare = `[ "${tools_sha256}" = "${AUDIT_TOOLS_SHA256}" ]`
	)

	lengthAt := auditExactTrimmedLine(hardeningScript, toolsLength)
	freshAt := auditExactTrimmedLine(hardeningScript, toolsDigest)
	compareAt := auditExactTrimmedLine(hardeningScript, toolsCompare)

	if lengthAt < 0 {
		t.Errorf("%s's model job hardening step holds no %q line: the tools digest it reads must be 64 characters long (issue #1071, ADR 0040)", auditWorkflow, toolsLength)
	}

	if freshAt < 0 {
		t.Errorf("%s's model job hardening step holds no %q line: it computes a fresh digest of the three /srv/audit/tools binaries to compare (issue #1071, ADR 0040)", auditWorkflow, toolsDigest)
	}

	if compareAt < 0 {
		t.Errorf("%s's model job hardening step holds no %q line: it compares the fresh tools digest with the recorded AUDIT_TOOLS_SHA256 (issue #1071, ADR 0040)", auditWorkflow, toolsCompare)
	}

	sudoRuleAt := -1
	sudoCheckAt := -1

	for i, line := range hardeningScript {
		if strings.Contains(line, "/etc/sudoers.d/runner") && strings.Contains(line, "rm ") && sudoRuleAt < 0 {
			sudoRuleAt = i
		}

		if strings.Contains(line, "-n /usr/bin/gnutrue") && sudoCheckAt < 0 {
			sudoCheckAt = i
		}
	}

	if sudoRuleAt < 0 {
		t.Errorf("%s's model job hardening step holds no line removing /etc/sudoers.d/runner with rm: the tools digest is compared once the runner user's sudo rule is gone (issue #1071, ADR 0040)", auditWorkflow)
	}

	if sudoCheckAt < 0 {
		t.Errorf("%s's model job hardening step holds no sudo -n true refusal: the tools digest is compared once sudo is gone (issue #1071, ADR 0040)", auditWorkflow)
	}

	for _, check := range []struct {
		name string
		at   int
	}{{"the tools digest length check", lengthAt}, {"the fresh tools digest", freshAt}, {"the tools digest comparison", compareAt}} {
		if check.at < 0 {
			continue
		}

		if sudoRuleAt >= 0 && check.at < sudoRuleAt {
			t.Errorf("%s's model job hardening step runs %s at line %d of its script, before removing /etc/sudoers.d/runner at line %d: the comparison runs once sudo is gone, as bin-sha256's does (issue #1071, ADR 0040)",
				auditWorkflow, check.name, check.at+1, sudoRuleAt+1)
		}

		if sudoCheckAt >= 0 && check.at < sudoCheckAt {
			t.Errorf("%s's model job hardening step runs %s at line %d of its script, before refusing a still-working sudo at line %d: the comparison runs once sudo is gone, as bin-sha256's does (issue #1071, ADR 0040)",
				auditWorkflow, check.name, check.at+1, sudoCheckAt+1)
		}
	}
}

// TestScheduledSecurityAuditWorkflowModelJobHashesDigestTools pins issue #1071
// part 3b: the digest tools the hardening step trusts - /usr/bin/gnusha256sum
// and /usr/bin/gnucut - are hashed in the model job's fetch step, the first
// after the read-only GNU coreutils check (issue #577), before any
// sudo-capable step runs sudo, recorded as the step output digest-tools-sha256, and
// checked again by the hardening step before it trusts them for the bin and
// tools digests.
func TestScheduledSecurityAuditWorkflowModelJobHashesDigestTools(t *testing.T) {
	t.Parallel()

	steps := auditJobSteps(auditJobLines(t, "model"))
	if len(steps) == 0 {
		t.Fatalf("%s's model job holds no steps: the job's fetch step, after the GNU coreutils check, hashes the digest tools (issues #1071 and #577)", auditWorkflow)
	}

	// The GNU coreutils check runs before it since issue #577: a check that only reads, which runs no
	// sudo either, so the digest step is still the first step that could change what the digest covers.
	first := steps[0]
	if first.name == "Check the GNU coreutils" && len(steps) > 1 {
		var gnuSudo []string
		for _, line := range auditStepRunLines(first) {
			gnuSudo = append(gnuSudo, auditShellCommandUses(line, []string{"sudo", "/usr/bin/sudo"})...)
		}

		if len(gnuSudo) > 0 {
			t.Errorf("%s's model job GNU coreutils check runs sudo (%q): it runs before the digest tools are hashed, so it may run no sudo-capable command (issues #1071 and #577, ADR 0040)", auditWorkflow, gnuSudo)
		}

		first = steps[1]
	}

	firstID := auditStepID(first)
	firstScript := auditStepRunLines(first)

	const (
		digestTools = `digest_tools_sha256="$(/usr/bin/gnusha256sum /usr/bin/gnusha256sum /usr/bin/gnucut | /usr/bin/gnusha256sum | /usr/bin/gnucut -d ' ' -f 1)"`
		record      = `echo "digest-tools-sha256=${digest_tools_sha256}" >> "${GITHUB_OUTPUT}"`
	)

	assignAt := auditExactTrimmedLine(firstScript, digestTools)
	recordAt := auditExactTrimmedLine(firstScript, record)

	if firstID == "" {
		t.Errorf("%s's model job first step %q has no id:, want the id the hardening step reads digest-tools-sha256 from (issue #1071, ADR 0040)", auditWorkflow, first.name)
	}

	if assignAt < 0 {
		t.Errorf("%s's model job first step %q holds no %q line: the fetch step hashes /usr/bin/gnusha256sum and /usr/bin/gnucut before any step runs sudo (issues #1071 and #577, ADR 0040)",
			auditWorkflow, first.name, digestTools)
	}

	if recordAt < 0 {
		t.Errorf("%s's model job first step %q holds no %q line: the first step records the digest tools' digest as the step output digest-tools-sha256 (issue #1071, ADR 0040)",
			auditWorkflow, first.name, record)
	}

	if assignAt >= 0 && recordAt >= 0 && recordAt < assignAt {
		t.Errorf("%s's model job first step %q records digest-tools-sha256 at line %d of its script, before assigning digest_tools_sha256 at line %d: the digest is assigned before it is recorded (issue #1071, ADR 0040)",
			auditWorkflow, first.name, recordAt+1, assignAt+1)
	}

	var sudoUses []string

	for _, line := range firstScript {
		sudoUses = append(sudoUses, auditShellCommandUses(line, []string{"sudo", "/usr/bin/sudo"})...)
	}

	if len(sudoUses) > 0 {
		t.Errorf("%s's model job first step %q runs sudo (%q): the digest tools are hashed in the first step, before any sudo-capable step runs (issue #1071, ADR 0040)",
			auditWorkflow, first.name, sudoUses)
	}

	hardening := auditStepByName(t, steps, "Stop Docker and remove the runner user's sudo rule")

	wantEnv := fmt.Sprintf("AUDIT_DIGEST_TOOLS_SHA256: ${{ steps.%s.outputs.digest-tools-sha256 }}", firstID)
	if firstID == "" {
		wantEnv = "AUDIT_DIGEST_TOOLS_SHA256: ${{ steps.<id>.outputs.digest-tools-sha256 }}"
	}

	if auditExactTrimmedLine(hardening.lines, wantEnv) < 0 {
		t.Errorf("%s's model job hardening step holds no %q env line: it reads the digest tools' digest the first step recorded (issue #1071, ADR 0040)",
			auditWorkflow, wantEnv)
	}

	hardeningScript := auditStepRunLines(hardening)

	const (
		digestToolsLength  = `[ "${#AUDIT_DIGEST_TOOLS_SHA256}" -eq 64 ]`
		digestToolsCompare = `[ "${digest_tools_sha256}" = "${AUDIT_DIGEST_TOOLS_SHA256}" ]`
	)

	lengthAt := auditExactTrimmedLine(hardeningScript, digestToolsLength)
	freshAt := auditExactTrimmedLine(hardeningScript, digestTools)
	compareAt := auditExactTrimmedLine(hardeningScript, digestToolsCompare)

	if lengthAt < 0 {
		t.Errorf("%s's model job hardening step holds no %q line: the digest tools' digest it reads must be 64 characters long (issue #1071, ADR 0040)", auditWorkflow, digestToolsLength)
	}

	if freshAt < 0 {
		t.Errorf("%s's model job hardening step holds no %q line: it recomputes the digest of /usr/bin/gnusha256sum and /usr/bin/gnucut to compare (issue #1071, ADR 0040)", auditWorkflow, digestTools)
	}

	if compareAt < 0 {
		t.Errorf("%s's model job hardening step holds no %q line: it compares the fresh digest tools digest with the recorded AUDIT_DIGEST_TOOLS_SHA256 (issue #1071, ADR 0040)", auditWorkflow, digestToolsCompare)
	}

	binDigestAt, toolsDigestAt := -1, -1

	for i, line := range hardeningScript {
		if strings.Contains(line, `bin_sha256="$(/usr/bin/gnusha256sum /srv/audit/bin/audit-exec`) && binDigestAt < 0 {
			binDigestAt = i
		}

		if strings.Contains(line, `tools_sha256="$(/usr/bin/gnusha256sum /srv/audit/tools/age`) && toolsDigestAt < 0 {
			toolsDigestAt = i
		}
	}

	for _, check := range []struct {
		name string
		at   int
	}{{"the digest tools length check", lengthAt}, {"the fresh digest tools digest", freshAt}, {"the digest tools comparison", compareAt}} {
		if check.at < 0 {
			continue
		}

		for _, trusted := range []struct {
			name string
			at   int
		}{{"the bin digest assignment", binDigestAt}, {"the tools digest assignment", toolsDigestAt}} {
			if trusted.at >= 0 && check.at > trusted.at {
				t.Errorf("%s's model job hardening step runs %s at line %d of its script, after %s at line %d: the digest tools are checked again before the hardening step trusts them (issue #1071, ADR 0040)",
					auditWorkflow, check.name, check.at+1, trusted.name, trusted.at+1)
			}
		}
	}
}

// TestModelJobSudoCapableStepsRunUnderAPrivilegedShell pins issue #1077 part
// 4: each sudo-capable step of the model job - the thirteen steps before the
// hardening step and the hardening step itself - runs its script under a bash
// that reads no BASH_ENV or other shell start-up file, as defence in depth
// against a start-up file racing the sudo rule's removal. The spelling is
// exactly `/usr/bin/bash --noprofile --norc -p -eo pipefail {0}`: GitHub's default bash
// options plus -p, so -p does not drop -e or -o pipefail. The test is scoped to
// the model job, whose "Download the Go modules" step shares its name with the
// checks job's, and holds every other model job step to no shell: line.
func TestModelJobSudoCapableStepsRunUnderAPrivilegedShell(t *testing.T) {
	t.Parallel()

	const privilegedShell = "/usr/bin/bash --noprofile --norc -p -eo pipefail {0}"

	lines := strings.Split(string(readRepositoryFile(t, auditWorkflow)), "\n")

	modelStart := slices.Index(lines, "  model:")
	if modelStart < 0 {
		t.Fatalf("%s holds no model job, want the job whose sudo-capable steps run under the privileged shell (issue #1077 part 4)", auditWorkflow)
	}

	modelEnd := slices.Index(lines, "  publish:")
	if modelEnd <= modelStart {
		t.Fatalf("%s holds no publish job after its model job, want the model job's bounds (issue #1077 part 4)", auditWorkflow)
	}

	model := lines[modelStart+1 : modelEnd]

	steps := []struct {
		name        string
		sudoCapable bool
	}{
		// The GNU check runs first since issue #577: every later step calls GNU's coreutils by the paths
		// it checks.
		{name: "Check the GNU coreutils", sudoCapable: true},
		{name: "Fetch the audited commit", sudoCapable: true},
		{name: "Download the Go modules", sudoCapable: true},
		{name: "Read the Claude Code pin", sudoCapable: true},
		{name: "Install the pinned tools", sudoCapable: true},
		{name: "Load the AppArmor profile for bubblewrap", sudoCapable: true},
		{name: "Build and install the audit's command wrapper", sudoCapable: true},
		{name: "List the run's artifacts and download the checks' ciphertext", sudoCapable: true},
		{name: "Decrypt the checks' results into the audit directory", sudoCapable: true},
		{name: "Copy the checkout into the audit directory", sudoCapable: true},
		{name: "Make the upload action's tree and the runner's node immutable", sudoCapable: true},
		{name: "Record the upload action's digests", sudoCapable: true},
		// The bubblewrap guard re-asserted before sudo goes (issue #577).
		{name: "Re-assert the bubblewrap AppArmor guard", sudoCapable: true},
		{name: "Stop Docker and remove the runner user's sudo rule", sudoCapable: true},
		{name: "Run the audit in Claude Code's sandbox"},
		{name: "Encrypt the audit's result to the publish key"},
		{name: "Verify the upload action's digests"},
		{name: "Upload the model's ciphertext"},
	}

	var gotNames, wantNames []string
	for _, line := range model {
		if name, ok := strings.CutPrefix(line, "      - name: "); ok {
			gotNames = append(gotNames, strings.TrimSpace(name))
		}
	}

	for _, step := range steps {
		wantNames = append(wantNames, step.name)
	}

	if !slices.Equal(gotNames, wantNames) {
		t.Fatalf("%s's model job holds steps %q, want %q: every sudo-capable step and each other model job step is accounted for (issue #1077 part 4)", auditWorkflow, gotNames, wantNames)
	}

	for _, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			t.Parallel()

			head := "      - name: " + step.name
			start := auditStepStart(model, head)
			if start < 0 {
				t.Fatalf("%s's model job holds no step named %q, want the step the case reads (issue #1077 part 4)", auditWorkflow, step.name)
			}

			var shells []string

			for _, line := range model[start+1 : auditStepEnd(model, start)] {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "#") {
					continue
				}

				if value, ok := strings.CutPrefix(trimmed, "shell:"); ok {
					shells = append(shells, strings.TrimSpace(value))
				}
			}

			if step.sudoCapable {
				if len(shells) != 1 || shells[0] != privilegedShell {
					t.Errorf("%s's model job step %q has shell: entries %q, want exactly one `shell: %s`: a privileged bash that keeps -e and -o pipefail (issue #1077 part 4)",
						auditWorkflow, step.name, shells, privilegedShell)
				}

				return
			}

			if len(shells) != 0 {
				t.Errorf("%s's model job step %q has shell: entries %q, want none: only the fourteen sudo-capable steps run under the privileged shell (issue #1077 part 4)",
					auditWorkflow, step.name, shells)
			}
		})
	}
}
