// Pins that the OpenTofu download dev/tofu.sh makes cannot hang a check (issue #434, finding 4 of the AI
// review of PR #433): a curl that waits for a stalled connection, or for a server that stops sending, has no
// deadline of its own, so `make check` (which runs make infra-check) would wait on it as long as the network
// keeps the socket open - and an agent's pane with it. Every curl invocation the script makes must therefore
// carry --connect-timeout and --max-time with a positive number of seconds.
//
// The test runs the script in a tree of its own: dev/tofu.sh keeps the tarball under bin/tofu, relative to the
// directory it runs in, and reads its pins from infra/tofu.yaml there, so a temporary tree holding a copy of
// the pins and an empty bin/ makes the tarball missing - which is the one path that downloads - without
// reading or writing the worktree's real cache. A fake curl first on PATH records its argv and refuses the
// download, so nothing reaches the network and the script stops before it would hash or extract anything.
//
// TestInfraWorkflowCurlsHaveTimeouts pins the same two flags, and the three of issue #795, on every curl of
// every workflow that downloads anything (workflowCurlFiles, in workflowcurl_test.go): the "Infra tools"
// workflow (its verify-tofu-pins job downloads OpenTofu's SHA256SUMS, signature and certificate), the "VM
// tools" workflow (its verify-pins job downloads Lima, cosign, gh and, since issue #791, otelcol-contrib's
// archives, which are some 100 MB each), ci.yml's lint-shell job (which installs the pinned shellcheck) and the
// scheduled security audit (which downloads its pinned tools, the audit's sandbox packages and, in publish,
// the two tools it scans with). It reads each workflow's text, so it runs no curl and needs no network either.
// A command continued over several lines is read as one, as the shell reads it. That a curl's worst case fits
// the step and the job that run it is TestInfraWorkflowCurlBudgetsFitTheirTimeouts' (workflowcurl_test.go).
package devenv_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const (
	// tofuDownloadScript is the wrapper dev/infra-check.sh, CI and the maintainer run every tofu command
	// through.
	tofuDownloadScript = "dev/tofu.sh"
	// tofuWorkflow is the "Infra tools" workflow, which downloads OpenTofu's checksums and signature with curl
	// of its own.
	tofuWorkflow = ".github/workflows/infra-tools.yml"
	// tofuDownloadPins is the pin file dev/tofu.sh reads from its working directory.
	tofuDownloadPins = "infra/tofu.yaml"
	// tofuCurlLogEnv names the file the fake curl appends its argv to.
	tofuCurlLogEnv = "SHIFT2EU_TEST_CURL_LOG"
)

// tofuFakeCurl records one invocation of curl - a curl line, then its arguments, one arg= line each - and
// refuses the download with the status curl gives a failed transfer, so the script stops as it would on a
// real network failure.
const tofuFakeCurl = `#!/bin/sh
{
  printf 'curl\n'
  for arg in "$@"; do printf 'arg=%s\n' "${arg}"; done
} >> "${SHIFT2EU_TEST_CURL_LOG:?set SHIFT2EU_TEST_CURL_LOG}"
echo "fake curl: refusing the download" >&2
exit 22
`

// TestTofuDownloadHasTimeouts pins that every curl dev/tofu.sh makes on the download path carries both a
// connection timeout and a total one, each a positive number of seconds.
func TestTofuDownloadHasTimeouts(t *testing.T) {
	t.Parallel()

	// The script reaches curl only after sed, uname, find, mkdir and mktemp have run: where one of them is
	// missing the test would report a download that never happened, not a timeout.
	for _, tool := range []string{"bash", "sed", "uname", "find", "mkdir", "mktemp"} {
		realTool(t, tool)
	}

	script := scriptPath(t, tofuDownloadScript)

	tree := t.TempDir()
	writeFileMode(t, filepath.Join(tree, tofuDownloadPins), []byte(readRepoFile(t, tofuDownloadPins)), 0o600)

	binDir := filepath.Join(t.TempDir(), "bin")
	writeFileMode(t, filepath.Join(binDir, "curl"), []byte(tofuFakeCurl), 0o700)

	logPath := filepath.Join(t.TempDir(), "curl.log")

	cmd := exec.Command("bash", script, "version")
	cmd.Dir = tree
	cmd.Env = envList(map[string]string{
		"PATH":         binDir + ":" + os.Getenv("PATH"),
		"HOME":         t.TempDir(),
		"TMPDIR":       t.TempDir(),
		tofuCurlLogEnv: logPath,
	})

	var stdout, stderr strings.Builder

	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err == nil {
		t.Errorf("%s exited 0 although the fake curl refused the download: stdout was:\n%s\nstderr was:\n%s",
			tofuDownloadScript, stdout.String(), stderr.String())
	}

	body, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("%s made no download, so its timeouts are unchecked (the fake curl recorded nothing in %s): stderr was:\n%s: %v",
			tofuDownloadScript, logPath, stderr.String(), err)
	}

	invocations := tofuCurlInvocations(string(body))
	if len(invocations) == 0 {
		t.Fatalf("%s made no curl call, so its timeouts are unchecked: stderr was:\n%s", tofuDownloadScript, stderr.String())
	}

	for i, args := range invocations {
		for _, flag := range []string{"--connect-timeout", "--max-time"} {
			value, ok := curlFlagValue(args, flag)
			if !ok {
				t.Errorf("curl invocation %d (%s) holds no %s: a download that stalls would hold make check, and an agent's pane, with no deadline",
					i+1, strings.Join(args, " "), flag)

				continue
			}

			seconds, err := strconv.Atoi(value)
			if err != nil || seconds <= 0 {
				t.Errorf("curl invocation %d (%s) sets %s %q, want a positive number of seconds",
					i+1, strings.Join(args, " "), flag, value)
			}
		}
	}
}

// tofuWorkflowCurl matches a curl invocation in a workflow: curl as a word of a shell command line, where a
// comment (skipped by the case below) or a URL is none.
var tofuWorkflowCurl = regexp.MustCompile(`(^|[\s;&|(])curl\s`)

// TestInfraWorkflowCurlsHaveTimeouts pins that every curl of every workflow that downloads anything carries
// --proto '=https' and --tlsv1.2, so a redirect cannot downgrade the download to http, and --connect-timeout,
// --max-time and --retry-max-time, each a positive number of seconds: a download that stalls would otherwise
// hold the check, and the pull request waiting on it, open (issue #434). Issue #795 added the two workflows whose
// downloads had no deadline of their own (ci.yml's lint-shell job and the scheduled security audit) and required
// --retry-max-time, without which --retry 3 repeats for as long as the socket allows. The otelcol-contrib
// archives are the largest assets of them, so a stalled one with no deadline would hold a check for as long as
// GitHub keeps the socket open. A per-file --max-time is allowed: the archives take longer than OpenTofu's
// checksums, and only a positive value is pinned here.
func TestInfraWorkflowCurlsHaveTimeouts(t *testing.T) {
	t.Parallel()

	for _, workflow := range workflowCurlFiles {
		t.Run(filepath.Base(workflow), func(t *testing.T) {
			t.Parallel()

			text := readRepoFile(t, workflow)
			if len(workflowCurlLines(text)) == 0 {
				t.Fatalf("%s holds no curl line, so this test checks nothing: its jobs download their assets with curl", workflow)
			}

			for _, problem := range workflowCurlFlagProblems(workflow, text) {
				t.Error(problem)
			}
		})
	}
}

// workflowCurl is one curl invocation of a workflow, as the shell reads it: the command's text, and the line of
// the file its first line is on.
type workflowCurl struct {
	line int
	text string
}

// workflowCurlLines returns the curl invocations a workflow makes, as the shell reads them: the lines of a
// command that continues with a backslash are joined, because a flag the step puts after a continuation is on
// the command all the same. A comment line runs nothing, so neither it nor its continuation is a call. The
// scan matches curl as a word of a command, which is how the workflows write it: not a comment and not a URL.
func workflowCurlLines(workflow string) []workflowCurl {
	var (
		calls   []workflowCurl
		command strings.Builder
		start   int
	)

	flush := func() {
		if text := strings.TrimSpace(command.String()); text != "" && tofuWorkflowCurl.MatchString(text) {
			calls = append(calls, workflowCurl{line: start, text: text})
		}

		command.Reset()
	}

	for i, line := range strings.Split(workflow, "\n") {
		if command.Len() == 0 {
			if strings.HasPrefix(strings.TrimSpace(line), "#") {
				continue
			}

			start = i + 1
		}

		if continued, ok := strings.CutSuffix(strings.TrimSpace(line), "\\"); ok {
			command.WriteString(continued)
			command.WriteString(" ")

			continue
		}

		command.WriteString(line)
		flush()
	}

	flush()

	return calls
}

// tofuCurlInvocations splits the fake curl's log into invocations: one list of arguments per curl line.
func tofuCurlInvocations(log string) [][]string {
	var (
		invocations [][]string
		current     []string
	)

	for _, line := range strings.Split(log, "\n") {
		switch {
		case line == "curl":
			if current != nil {
				invocations = append(invocations, current)
			}

			current = []string{}
		case strings.HasPrefix(line, "arg="):
			current = append(current, strings.TrimPrefix(line, "arg="))
		}
	}

	if current != nil {
		invocations = append(invocations, current)
	}

	return invocations
}

// curlFlagValue returns the value an invocation gives flag, whether it is written as "--flag value" or as
// "--flag=value".
func curlFlagValue(args []string, flag string) (string, bool) {
	for i, arg := range args {
		if arg == flag {
			if i+1 < len(args) {
				return args[i+1], true
			}

			return "", false
		}

		if value, ok := strings.CutPrefix(arg, flag+"="); ok {
			return value, true
		}
	}

	return "", false
}
