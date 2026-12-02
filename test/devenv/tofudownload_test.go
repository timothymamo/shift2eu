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
// TestInfraWorkflowCurlsHaveTimeouts pins the same flags, and those of issue #795, on every curl of every
// workflow of the repository (.github/workflows/*.yml and *.yaml, read through workflowFiles in
// workflowcurl_test.go): the "Infra tools" workflow (its verify-tofu-pins job downloads OpenTofu's SHA256SUMS,
// signature and certificate), the "VM tools" workflow (its verify-pins job downloads Lima, cosign, gh and, since
// issue #791, otelcol-contrib's archives, which are some 100 MB each), ci.yml's lint-shell job (which installs
// the pinned shellcheck) and the scheduled security audit (which downloads its pinned tools, the audit's sandbox
// packages and, in publish, the two tools it scans with). It reads each workflow's text, so it runs no curl and
// needs no network either. A command continued over several lines is read as one, as the shell reads it. That a
// curl's worst case fits the step and the job that run it is TestInfraWorkflowCurlBudgetsFitTheirTimeouts'
// (workflowcurl_test.go).
package devenv_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

// TestInfraWorkflowCurlsHaveTimeouts pins that every curl of every workflow carries --proto '=https' and
// --tlsv1.2, so a redirect cannot downgrade the download to http, and --connect-timeout and --max-time, each a
// positive number of seconds: a download that stalls would otherwise hold the check, and the pull request
// waiting on it, open (issue #434). Issue #795 added the workflows whose downloads had no deadline of their own
// (ci.yml's lint-shell job and the scheduled security audit) and pinned --retry-max-time to --retry: without the
// budget --retry 3 repeats for as long as the socket allows, and without --retry the budget is a flag that
// promises a retry curl never makes. The otelcol-contrib archives are the largest assets of them, so a stalled
// one with no deadline would hold a check for as long as GitHub keeps the socket open. A per-file --max-time is
// allowed: the archives take longer than OpenTofu's checksums, and only a positive value is pinned here.
func TestInfraWorkflowCurlsHaveTimeouts(t *testing.T) {
	t.Parallel()

	files := workflowFiles(t)

	// A scan this wide could quietly stop finding what it exists for: every workflow that downloads with curl
	// today must still be read, and still hold a curl, so a pattern that stopped matching fails here instead of
	// passing over nothing.
	for _, workflow := range workflowKnownCurlFiles {
		if !slices.Contains(files, workflow) {
			t.Errorf("%s is not among the workflows these checks read (%v), so its downloads go unchecked (issue #795)", workflow, files)
		}

		if calls := workflowCurlLines(readRepoFile(t, workflow)); len(calls) == 0 {
			t.Errorf("%s holds no curl line, so this test checks nothing of its downloads: its jobs download their assets with curl (issue #795)", workflow)
		}
	}

	for _, workflow := range files {
		t.Run(filepath.Base(workflow), func(t *testing.T) {
			t.Parallel()

			for _, problem := range workflowCurlFlagProblems(workflow, readRepoFile(t, workflow)) {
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

// workflowCurlLines returns the curl invocations a workflow makes, as the shell reads them: one per command of
// its run: scripts that runs curl.
func workflowCurlLines(workflow string) []workflowCurl {
	var calls []workflowCurl

	for _, command := range workflowCommands(workflow) {
		if workflowCurlCommand.MatchString(command.text) {
			calls = append(calls, workflowCurl{line: command.line, text: command.text})
		}
	}

	return calls
}

// workflowCommands returns the commands a workflow's run: scripts run, as the shell reads them: the lines of a
// command that continues with a backslash are joined, because a flag the step puts after a continuation is on
// the command all the same. A comment line runs nothing, so neither it nor its continuation is a command. Each
// command keeps the line its first line is on, which is where a message names it.
func workflowCommands(workflow string) []workflowCurl {
	var (
		commands []workflowCurl
		command  strings.Builder
		start    int
	)

	flush := func() {
		if text := strings.TrimSpace(command.String()); text != "" {
			commands = append(commands, workflowCurl{line: start, text: text})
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

	return commands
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

// curlFlagValues returns every value an invocation gives flag, in the order the arguments write them, whether as
// "--flag value" or as "--flag=value".
func curlFlagValues(args []string, flag string) []string {
	var values []string

	for i, arg := range args {
		if arg == flag {
			if i+1 < len(args) {
				values = append(values, args[i+1])
			}

			continue
		}

		if value, ok := strings.CutPrefix(arg, flag+"="); ok {
			values = append(values, value)
		}
	}

	return values
}

// curlFlagValue returns the value an invocation gives flag last: curl reads the last occurrence of a flag it is
// given twice, so that is the one that holds.
func curlFlagValue(args []string, flag string) (string, bool) {
	values := curlFlagValues(args, flag)
	if len(values) == 0 {
		return "", false
	}

	return values[len(values)-1], true
}
