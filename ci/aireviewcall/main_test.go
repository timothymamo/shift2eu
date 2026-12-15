package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const (
	callerFixture = "internal/calledcheck/testdata/caller.yml"
	calledFixture = "internal/calledcheck/testdata/valid.yml"
	repoCaller    = "../../.github/workflows/ai-review.yml"

	annotationPrefix = "::error title=AI review called workflow::"

	checkValidOutput = "agent-ci's ai-review.yml holds the caller's four properties\n"
)

func runCLI(args []string) (int, string, string) {
	var stdout, stderr bytes.Buffer

	code := run(args, &stdout, &stderr)

	return code, stdout.String(), stderr.String()
}

func readFile(t *testing.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	return string(data)
}

func writeTemp(t *testing.T, name, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func replaceOnce(t *testing.T, src, old, new string) string {
	t.Helper()

	if n := strings.Count(src, old); n != 1 {
		t.Fatalf("replaceOnce: %q occurs %d times, want once", old, n)
	}

	return strings.Replace(src, old, new, 1)
}

func oneErrorLine(t *testing.T, stderr string) string {
	t.Helper()

	if strings.Count(stderr, "\n") != 1 || strings.Contains(stderr, "\r") {
		t.Fatalf("stderr = %q, want one CR-less line", stderr)
	}

	if !strings.HasPrefix(stderr, annotationPrefix) {
		t.Fatalf("stderr = %q, want it to start with %q", stderr, annotationPrefix)
	}

	return stderr
}

func TestPinCommand(t *testing.T) {
	t.Parallel()

	caller := readFile(t, callerFixture)
	const sha = "c247fc5fd63a698476cf9d49f511692eae33dddc"

	pinRE := regexp.MustCompile(`@([0-9a-f]{40}) # v[0-9]+\.[0-9]+\.[0-9]+`)
	realCaller := readFile(t, repoCaller)
	m := pinRE.FindStringSubmatch(realCaller)
	if m == nil {
		t.Fatalf("%s holds no agent-ci pin line", repoCaller)
	}

	tests := []struct {
		name     string
		path     string
		wantCode int
		wantOut  string
	}{
		{
			name:     "the caller fixture",
			path:     callerFixture,
			wantCode: 0,
			wantOut:  sha + "\n",
		},
		{
			name:     "the repository's real ai-review.yml",
			path:     repoCaller,
			wantCode: 0,
			wantOut:  m[1] + "\n",
		},
		{
			name:     "no pin",
			path:     writeTemp(t, "caller.yml", "name: AI review\njobs:\n  review:\n    permissions:\n      contents: read\n"),
			wantCode: 1,
		},
		{
			name:     "two pins",
			path:     writeTemp(t, "caller.yml", replaceOnce(t, caller, "@"+sha+" # v0.2.1", "@"+sha+" # v0.2.1\n    uses: timothymamo/agent-ci/.github/workflows/ai-review.yml@"+sha+" # v0.2.1")),
			wantCode: 1,
		},
		{
			name:     "a short commit",
			path:     writeTemp(t, "caller.yml", replaceOnce(t, caller, sha, sha[:39])),
			wantCode: 1,
		},
		{
			name:     "no release comment",
			path:     writeTemp(t, "caller.yml", replaceOnce(t, caller, " # v0.2.1", "")),
			wantCode: 1,
		},
		{
			name:     "a branch",
			path:     writeTemp(t, "caller.yml", replaceOnce(t, caller, "@"+sha, "@main")),
			wantCode: 1,
		},
		{
			name:     "a tag",
			path:     writeTemp(t, "caller.yml", replaceOnce(t, caller, "@"+sha, "@v0.2.1")),
			wantCode: 1,
		},
		{
			name:     "a caller file over the 1 MiB cap",
			path:     writeTemp(t, "caller.yml", caller+strings.Repeat("# padding\n", 1<<17)),
			wantCode: 1,
		},
		{
			name:     "an unreadable caller file",
			path:     filepath.Join(t.TempDir(), "missing.yml"),
			wantCode: 1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			code, stdout, stderr := runCLI([]string{"pin", "-caller", tc.path})

			if code != tc.wantCode {
				t.Errorf("run(pin) = %d, want %d (stdout %q, stderr %q)", code, tc.wantCode, stdout, stderr)
			}

			if tc.wantCode != 0 {
				if stdout != "" {
					t.Errorf("stdout = %q, want nothing on a failure", stdout)
				}

				oneErrorLine(t, stderr)

				return
			}

			if stdout != tc.wantOut {
				t.Errorf("stdout = %q, want %q", stdout, tc.wantOut)
			}

			if stderr != "" {
				t.Errorf("stderr = %q, want nothing", stderr)
			}
		})
	}
}

func TestCheckCommand(t *testing.T) {
	t.Parallel()

	called := readFile(t, calledFixture)

	t.Run("the valid called workflow passes", func(t *testing.T) {
		t.Parallel()

		code, stdout, stderr := runCLI([]string{"check", "-called", calledFixture})

		if code != 0 {
			t.Errorf("run(check) = %d, want 0 (stderr %q)", code, stderr)
		}

		if stdout != checkValidOutput {
			t.Errorf("stdout = %q, want %q", stdout, checkValidOutput)
		}

		if stderr != "" {
			t.Errorf("stderr = %q, want nothing", stderr)
		}
	})

	t.Run("one violation is one escaped ::error line", func(t *testing.T) {
		t.Parallel()

		path := writeTemp(t, "called.yml", replaceOnce(t, called, "    environment: ai-review\n", "    environment: production\n"))
		code, stdout, stderr := runCLI([]string{"check", "-called", path})

		if code != 1 {
			t.Errorf("run(check) = %d, want 1 (stdout %q, stderr %q)", code, stdout, stderr)
		}

		if stdout != "" {
			t.Errorf("stdout = %q, want nothing on a failure", stdout)
		}

		line := oneErrorLine(t, stderr)
		if !regexp.MustCompile(`^::error title=AI review called workflow::line [0-9]+: environment: .+$`).MatchString(strings.TrimSuffix(line, "\n")) {
			t.Errorf("stderr = %q, want line <n>: environment: <message>", line)
		}
	})

	t.Run("a called workflow over the 1 MiB cap fails", func(t *testing.T) {
		t.Parallel()

		path := writeTemp(t, "called.yml", called+strings.Repeat("# padding\n", 1<<17))
		code, stdout, stderr := runCLI([]string{"check", "-called", path})

		if code != 1 {
			t.Errorf("run(check) = %d, want 1", code)
		}

		if stdout != "" {
			t.Errorf("stdout = %q, want nothing on a failure", stdout)
		}

		oneErrorLine(t, stderr)
	})

	t.Run("an unreadable called workflow fails", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "missing.yml")
		code, stdout, stderr := runCLI([]string{"check", "-called", path})

		if code != 1 {
			t.Errorf("run(check) = %d, want 1", code)
		}

		if stdout != "" {
			t.Errorf("stdout = %q, want nothing on a failure", stdout)
		}

		oneErrorLine(t, stderr)
	})

	t.Run("a called file's CR on an offending line is escaped in the one ::error line", func(t *testing.T) {
		t.Parallel()

		path := writeTemp(t, "called.yml", replaceOnce(t, called, "    environment: ai-review\n", "    environment: production\r::warning::x\n"))
		code, stdout, stderr := runCLI([]string{"check", "-called", path})

		if code != 1 {
			t.Errorf("run(check) = %d, want 1 (stdout %q, stderr %q)", code, stdout, stderr)
		}

		if stdout != "" {
			t.Errorf("stdout = %q, want nothing on a failure", stdout)
		}

		line := oneErrorLine(t, stderr)
		if !strings.Contains(line, "%0D") {
			t.Errorf("stderr = %q, want it to contain %%0D: a CR in the called file must not break the one ::error line", line)
		}
	})

	t.Run("a called path's CR, LF and % are escaped in the one ::error line", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "called\n::warning::injected\r100%.yml")
		code, stdout, stderr := runCLI([]string{"check", "-called", path})

		if code != 1 {
			t.Errorf("run(check) = %d, want 1", code)
		}

		if stdout != "" {
			t.Errorf("stdout = %q, want nothing on a failure", stdout)
		}

		line := oneErrorLine(t, stderr)
		for _, want := range []string{"%0A", "%0D", "%25"} {
			if !strings.Contains(line, want) {
				t.Errorf("stderr = %q, want it to contain %q", line, want)
			}
		}
	})
}

func TestUsageErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args []string
	}{
		{name: "no subcommand", args: nil},
		{name: "an unknown subcommand", args: []string{"unknown"}},
		{name: "pin without -caller", args: []string{"pin"}},
		{name: "check without -called", args: []string{"check"}},
		{name: "pin with an unknown flag", args: []string{"pin", "-nope"}},
		{name: "pin with a positional argument", args: []string{"pin", "-caller", callerFixture, "extra"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			code, stdout, stderr := runCLI(tc.args)

			if code != 2 {
				t.Errorf("run(%v) = %d, want 2 (stdout %q, stderr %q)", tc.args, code, stdout, stderr)
			}

			if stdout != "" {
				t.Errorf("stdout = %q, want nothing on a usage error", stdout)
			}

			if strings.TrimSpace(stderr) == "" {
				t.Errorf("stderr is empty, want a usage message")
			}
		})
	}
}
