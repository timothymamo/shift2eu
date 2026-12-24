package architecture_test

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// fakeCurl is the curl the pinned-tool scripts find on PATH. It records each
// call as a line "#curl" and a tab and its arguments, and never reaches the
// network: with SHIFT2EU_FAKE_CURL_WRITE set it writes a file that is not the
// pinned archive to its -o path and succeeds, as a download that was tampered
// with would; otherwise it fails as curl does on an HTTP error.
const fakeCurl = `#!/bin/sh
printf '#curl\t%s\n' "$*" >> "${SHIFT2EU_FAKE_LINT_RECORD}"
out=
while [ "$#" -gt 0 ]; do
	if [ "$1" = -o ]; then
		out="$2"
		shift
	fi
	shift
done
if [ -n "${out}" ] && [ -n "${SHIFT2EU_FAKE_CURL_WRITE:-}" ]; then
	printf 'not the pinned archive\n' > "${out}"
	exit 0
fi
exit 22
`

// fakePinnedTool is the actionlint or gitleaks make lint-core runs from the
// pinned tool's cache: @TOOL@ is replaced by its name. It records each call as a
// line "#<name>", a tab and SHELLCHECK_OPTS (unsetShellcheckOpts when it is not
// set), then a tab and each argument, and fails when SHIFT2EU_FAKE_LINT_FAIL is
// its name.
const fakePinnedTool = `#!/bin/sh
{ printf '#@TOOL@\t%s' "${SHELLCHECK_OPTS-<unset>}"; printf '\t%s' "$@"; printf '\n'; } >> "${SHIFT2EU_FAKE_LINT_RECORD}"
if [ "${SHIFT2EU_FAKE_LINT_FAIL}" = "@TOOL@" ]; then
	exit 3
fi
exit 0
`

// pinnedToolScripts are the scripts of dev/ that fetch a pinned release and
// check it by SHA-256 before they cache and run it (docs/adr/0057), by the
// tool's name.
var pinnedToolScripts = map[string]string{
	"actionlint": "dev/actionlint.sh",
	"gitleaks":   "dev/gitleaks.sh",
}

// lintCoreSources are the files a copy of the repository needs for make
// lint-core: the Makefile with the mk/ files it includes, and the three scripts
// lint-core runs.
var lintCoreSources = []string{
	"Makefile", "mk/shift2eu.mk", "mk/lang.mk", "mk/gate-check.mk",
	"dev/shellcheck.sh", "dev/actionlint.sh", "dev/gitleaks.sh",
}

// lintCoreData are the files those scripts read instead of running, which the
// copy needs all the same: dev/gitleaks.toml is the one configuration
// dev/gitleaks.sh hands gitleaks with --config, and gitleaks itself stops on a
// configuration it cannot read (issue #975).
var lintCoreData = []string{"dev/gitleaks.toml"}

// pinnedVersion matches a pinned-tool script's version line.
var pinnedVersion = regexp.MustCompile(`(?m)^version="([^"]*)"$`)

// TestMakeLintCoreRunsShellcheckActionlintAndGitleaks pins make lint-core
// (docs/adr/0057), the checks make check runs whatever the language:
// dev/shellcheck.sh, then dev/actionlint.sh handing actionlint the shellcheck it
// found on PATH, then dev/gitleaks.sh scanning the history with --redact, each
// once, every one of them even after one fails, and make lint-core failing when
// any did. SHELLCHECK_OPTS reaches neither shellcheck nor actionlint's
// shellcheck. It runs in a copy of the repository's make files and the three
// scripts, with fakes for shellcheck, actionlint and gitleaks, the last two
// placed where the scripts cache the pinned releases, so nothing is fetched.
func TestMakeLintCoreRunsShellcheckActionlintAndGitleaks(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		fail     string
		env      map[string]string
		wantExit bool
	}{
		{name: "all three pass", wantExit: true},
		{name: "a failing shellcheck fails make lint-core after the other two", fail: "shellcheck"},
		{name: "a failing actionlint fails make lint-core after the other two", fail: "actionlint"},
		{name: "a failing gitleaks fails make lint-core after the other two", fail: "gitleaks"},
		{
			name:     "an exported SHELLCHECK_OPTS reaches neither shellcheck nor actionlint",
			env:      map[string]string{"SHELLCHECK_OPTS": "--exclude=SC2086 --severity=error"},
			wantExit: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			work := lintCoreClone(t)
			fakeDir := t.TempDir()
			record := filepath.Join(t.TempDir(), "record")

			writeFakeShellcheck(t, fakeDir)
			writeFakeCurl(t, fakeDir)

			env := map[string]string{
				"PATH":                      fakeDir + string(os.PathListSeparator) + os.Getenv("PATH"),
				"SHIFT2EU_FAKE_LINT_RECORD": record,
			}

			for name, value := range tc.env {
				env[name] = value
			}

			if tc.fail != "" {
				env["SHIFT2EU_FAKE_LINT_FAIL"] = tc.fail
			}

			cmd := exec.CommandContext(t.Context(), "make", "-s", "-C", work, "lint-core")
			cmd.Env = makeEnv(env)

			out, err := cmd.CombinedOutput()

			switch {
			case tc.wantExit && err != nil:
				t.Fatalf("make lint-core: %v, want it to succeed\n%s", err, out)
			case !tc.wantExit && err == nil:
				t.Fatalf("make lint-core succeeded, want it to fail on %s\n%s", tc.fail, out)
			case !tc.wantExit && !strings.Contains(string(out), "lint-core: failed for: "+tc.fail):
				t.Errorf("make lint-core failing on %s said %q, want it to name %s", tc.fail, out, tc.fail)
			}

			calls := readToolCalls(t, record)

			wantTools := []string{"shellcheck", "actionlint", "gitleaks"}
			if diff := cmp.Diff(wantTools, toolNames(calls)); diff != "" {
				t.Fatalf("make lint-core's calls, in order (-want +got):\n%s\n%s", diff, out)
			}

			for _, call := range calls[:2] {
				if call.ShellcheckOpts != unsetShellcheckOpts {
					t.Errorf("make lint-core ran %s with SHELLCHECK_OPTS=%q, want it unset: shellcheck puts its words before its own arguments, and --norc does not stop them",
						call.Tool, call.ShellcheckOpts)
				}
			}

			wantActionlint := []string{"-shellcheck=" + filepath.Join(fakeDir, "shellcheck")}
			if diff := cmp.Diff(wantActionlint, calls[1].Args); diff != "" {
				t.Errorf("actionlint's arguments (-want +got): it must be handed the shellcheck dev/actionlint.sh found, since actionlint switches its shellcheck check off for one it cannot run:\n%s", diff)
			}

			// gitleaks scans the history reachable from HEAD, the range
			// --log-opts=HEAD names, never prints a secret it finds, and honours no
			// inline allow comment (--ignore-gitleaks-allow): a comment holding
			// gitleaks' inline allow marker on a line of the scanned history would
			// otherwise silence the rule for that line, so a PR could carry the one
			// comment that makes the required Lint check pass over its own secret;
			// a known false positive goes into .gitleaksignore by fingerprint
			// instead. It also passes --config naming the repository's
			// dev/gitleaks.toml, resolved from the script's own directory, which adds
			// the post-quantum keys in any case and lower-case legacy keys;
			// upper-case legacy keys stay with the default rule (issue #975). A run
			// over the whole object database would read commits no branch reaches; the
			// order after git is the script's own, so only the set is pinned.
			wantGitleaks := []string{
				"git",
				"--config", filepath.Join(work, "dev", "gitleaks.toml"),
				"--log-opts=HEAD", "--ignore-gitleaks-allow", "--redact", "--no-banner",
			}

			if len(calls[2].Args) == 0 || calls[2].Args[0] != "git" {
				t.Errorf("gitleaks's arguments are %q, want them to start with git: it scans a git repository\n", calls[2].Args)
			} else {
				got, want := slices.Clone(calls[2].Args[1:]), slices.Clone(wantGitleaks[1:])
				slices.Sort(got)
				slices.Sort(want)

				if diff := cmp.Diff(want, got); diff != "" {
					t.Errorf("gitleaks's arguments after git (-want +got): it scans the history reachable from HEAD, never prints a secret it finds, and honours no inline allow comment, so an inline allow comment in a PR's own diff cannot silence the Lint check:\n%s", diff)
				}
			}
		})
	}
}

// TestShellcheckScriptChecksEveryTrackedShellScript pins that dev/shellcheck.sh
// hands shellcheck exactly the scripts IsShellScript picks in the repository,
// the rule test/lint holds their directives to, so dev/shellcheck.sh and
// test/lint cannot drift apart, with --norc, every severity and "--", and with
// SHELLCHECK_OPTS unset (issue #164).
func TestShellcheckScriptChecksEveryTrackedShellScript(t *testing.T) {
	t.Parallel()

	root, err := filepath.Abs(repoRoot)
	if err != nil {
		t.Fatalf("resolve %q: %v", repoRoot, err)
	}

	fakeDir := t.TempDir()
	record := filepath.Join(t.TempDir(), "record")

	writeFakeShellcheck(t, fakeDir)

	cmd := exec.CommandContext(t.Context(), filepath.Join(root, "dev", "shellcheck.sh"))
	cmd.Dir = root
	cmd.Env = makeEnv(map[string]string{
		"PATH":                      fakeDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"SHIFT2EU_FAKE_LINT_RECORD": record,
		"SHELLCHECK_OPTS":           "--exclude=SC2086",
	})

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("dev/shellcheck.sh: %v\n%s", err, out)
	}

	calls := readToolCalls(t, record)
	if len(calls) != 1 || calls[0].Tool != "shellcheck" {
		t.Fatalf("dev/shellcheck.sh made the calls %+v, want exactly one shellcheck", calls)
	}

	if calls[0].ShellcheckOpts != unsetShellcheckOpts {
		t.Errorf("dev/shellcheck.sh ran shellcheck with SHELLCHECK_OPTS=%q, want it unset", calls[0].ShellcheckOpts)
	}

	want := append(slices.Clone(wantShellcheckFlags), trackedShellScripts(t, root)...)
	if diff := cmp.Diff(want, calls[0].Args); diff != "" {
		t.Errorf("dev/shellcheck.sh ran shellcheck with the wrong arguments, want %q and every tracked shell script, as test/internal/shellcheck's IsShellScript picks them, in git's order (-want +got):\n%s",
			wantShellcheckFlags, diff)
	}
}

// TestPinnedToolScriptsRefuseADigestMismatch pins the check that makes a
// fetched release safe to run (docs/adr/0057): when the archive dev/actionlint.sh
// or dev/gitleaks.sh downloads is not the one whose SHA-256 the script pins, the
// script fails, says so, runs nothing and leaves nothing in its cache that a
// later run would trust. curl is a fake that writes another file.
func TestPinnedToolScriptsRefuseADigestMismatch(t *testing.T) {
	t.Parallel()

	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64":
	default:
		t.Skipf("the scripts pin no release for %s/%s", runtime.GOOS, runtime.GOARCH)
	}

	root, err := filepath.Abs(repoRoot)
	if err != nil {
		t.Fatalf("resolve %q: %v", repoRoot, err)
	}

	for _, tool := range slices.Sorted(maps.Keys(pinnedToolScripts)) {
		script := pinnedToolScripts[tool]

		t.Run(tool, func(t *testing.T) {
			t.Parallel()

			body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(script)))
			if err != nil {
				t.Fatalf("read %s: %v", script, err)
			}

			work := t.TempDir()
			fakeDir := t.TempDir()
			record := filepath.Join(t.TempDir(), "record")

			if err := os.Mkdir(filepath.Join(work, "dev"), 0o700); err != nil {
				t.Fatalf("make dev: %v", err)
			}

			writeExecutable(t, filepath.Join(work, filepath.FromSlash(script)), body)
			writeFakeCurl(t, fakeDir)
			writeFakeShellcheck(t, fakeDir)

			cmd := exec.CommandContext(t.Context(), filepath.Join(work, filepath.FromSlash(script)))
			cmd.Dir = work
			cmd.Env = makeEnv(map[string]string{
				"PATH":                      fakeDir + string(os.PathListSeparator) + os.Getenv("PATH"),
				"SHIFT2EU_FAKE_LINT_RECORD": record,
				"SHIFT2EU_FAKE_CURL_WRITE":  "1",
			})

			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("%s succeeded on an archive that is not the pinned one, want it to fail\n%s", script, out)
			}

			if !strings.Contains(string(out), "does not match the pinned") {
				t.Errorf("%s on an archive that is not the pinned one said %q, want it to say the SHA-256 does not match the pin", script, out)
			}

			calls := readToolCalls(t, record)
			if names := toolNames(calls); !slices.Equal(names, []string{"curl"}) {
				t.Errorf("%s made the calls %q, want exactly one curl and nothing run", script, names)
			}

			version := pinnedVersion.FindStringSubmatch(string(body))
			if version == nil {
				t.Fatalf("%s holds no version=\"...\" line", script)
			}

			cache := filepath.Join(work, ".cache", tool, version[1])

			entries, err := os.ReadDir(cache)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("read %s: %v", cache, err)
			}

			for _, entry := range entries {
				t.Errorf("%s left %s in its cache after a failed check: a later run must find nothing to trust", script, entry.Name())
			}
		})
	}
}

// pinnedDigest matches one SHA-256 line of a pinned-tool script, with the
// renovate comment above it: its digestVersion, then the platform and the
// digest.
var pinnedDigest = regexp.MustCompile(`(?m)^# renovate: datasource=github-release-attachments depName=(\S+) digestVersion=(\S+)\nsha256_([a-z0-9]+_[a-z0-9]+)="([^"]*)"$`)

// TestPinnedToolScriptsPinsAgree holds each pinned-tool script's pins to one
// release (CLAUDE.md rule 7, docs/adr/0057): a v-prefixed X.Y.Z version under
// its github-releases renovate comment, and a 64-digit SHA-256 for each of the
// four platforms the scripts run on, each under a github-release-attachments
// comment of the same project whose digestVersion is the version, the comment
// Renovate moves the digest with.
func TestPinnedToolScriptsPinsAgree(t *testing.T) {
	t.Parallel()

	wantProject := map[string]string{"actionlint": "kjanat/actionlint", "gitleaks": "gitleaks/gitleaks"}

	for _, tool := range slices.Sorted(maps.Keys(pinnedToolScripts)) {
		script := pinnedToolScripts[tool]

		t.Run(tool, func(t *testing.T) {
			t.Parallel()

			body, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(script)))
			if err != nil {
				t.Fatalf("read %s: %v", script, err)
			}

			project := wantProject[tool]

			versionLine := regexp.MustCompile(`(?m)^# renovate: datasource=github-releases depName=` + regexp.QuoteMeta(project) + `\nversion="(v[0-9]+\.[0-9]+\.[0-9]+)"$`)

			m := versionLine.FindStringSubmatch(string(body))
			if m == nil {
				t.Fatalf("%s pins no version=\"vX.Y.Z\" under a renovate github-releases comment for %s", script, project)
			}

			version := m[1]
			platforms := map[string]bool{}

			for _, d := range pinnedDigest.FindAllStringSubmatch(string(body), -1) {
				if d[1] != project {
					t.Errorf("%s: the digest of %s is under a renovate comment for %s, want %s", script, d[3], d[1], project)
				}

				if d[2] != version {
					t.Errorf("%s: the digest of %s has digestVersion=%s, want the pinned %s", script, d[3], d[2], version)
				}

				if !shellcheckDigest.MatchString(d[4]) {
					t.Errorf("%s: the digest of %s is %q, want 64 hexadecimal digits", script, d[3], d[4])
				}

				platforms[d[3]] = true
			}

			want := []string{"darwin_amd64", "darwin_arm64", "linux_amd64", "linux_arm64"}
			if diff := cmp.Diff(want, slices.Sorted(maps.Keys(platforms))); diff != "" {
				t.Errorf("%s: the platforms with a digest under its renovate comment (-want +got):\n%s", script, diff)
			}

			// Each platform's digest is assigned once and read once.
			if got := strings.Count(string(body), "sha256_"); got != 2*len(want) {
				t.Errorf("%s names sha256_ %d times, want %d: a digest outside the renovate-commented lines would not move with the version", script, got, 2*len(want))
			}
		})
	}
}

// toolCall is one call of a fake tool, as it recorded it.
type toolCall struct {
	Tool           string
	ShellcheckOpts string
	Args           []string
}

// readToolCalls reads the calls the fakes recorded, in order, or none when
// nothing was recorded.
func readToolCalls(t *testing.T, path string) []toolCall {
	t.Helper()

	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	if err != nil {
		t.Fatalf("read the fakes' record: %v", err)
	}

	var calls []toolCall

	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		tool, rest, ok := strings.Cut(line, "\t")
		if !ok || !strings.HasPrefix(tool, "#") {
			t.Fatalf("record line %q is no fake tool's call", line)
		}

		call := toolCall{Tool: strings.TrimPrefix(tool, "#")}

		if call.Tool == "curl" {
			call.Args = strings.Fields(rest)
		} else {
			fields := strings.Split(rest, "\t")
			call.ShellcheckOpts, call.Args = fields[0], fields[1:]
		}

		calls = append(calls, call)
	}

	return calls
}

// toolNames returns the tools of calls, in order.
func toolNames(calls []toolCall) []string {
	names := make([]string, 0, len(calls))

	for _, call := range calls {
		names = append(names, call.Tool)
	}

	return names
}

// writeFakeCurl writes the fake curl into dir, executable.
func writeFakeCurl(t *testing.T, dir string) {
	t.Helper()

	writeExecutable(t, filepath.Join(dir, "curl"), []byte(fakeCurl))
}

// lintCoreClone copies the files make lint-core reads and runs into a git
// repository of its own, tracked, and places the fake actionlint and gitleaks
// where dev/actionlint.sh and dev/gitleaks.sh cache the pinned releases, so they
// run the fakes and fetch nothing. It returns the clone's directory.
func lintCoreClone(t *testing.T) string {
	t.Helper()

	work := t.TempDir()

	for _, rel := range lintCoreSources {
		body, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}

		if err := os.MkdirAll(filepath.Join(work, filepath.Dir(filepath.FromSlash(rel))), 0o700); err != nil {
			t.Fatalf("make the directory of %s: %v", rel, err)
		}

		writeExecutable(t, filepath.Join(work, filepath.FromSlash(rel)), body)
	}

	for _, rel := range lintCoreData {
		body, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}

		if err := os.WriteFile(filepath.Join(work, filepath.FromSlash(rel)), body, 0o600); err != nil { //nolint:gosec // G703: under the test's own temporary directory; rel is one of lintCoreData's fixed paths, never a value from outside
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	for _, tool := range slices.Sorted(maps.Keys(pinnedToolScripts)) {
		script := pinnedToolScripts[tool]

		body, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(script)))
		if err != nil {
			t.Fatalf("read %s: %v", script, err)
		}

		version := pinnedVersion.FindStringSubmatch(string(body))
		if version == nil {
			t.Fatalf("%s holds no version=\"...\" line", script)
		}

		cache := filepath.Join(work, ".cache", tool, version[1])
		if err := os.MkdirAll(cache, 0o700); err != nil { //nolint:gosec // G703: under the test's own temporary directory; the version is pinnedVersion's match in a tracked dev/ script
			t.Fatalf("make %s: %v", cache, err)
		}

		writeExecutable(t, filepath.Join(cache, tool), []byte(strings.ReplaceAll(fakePinnedTool, "@TOOL@", tool)))
	}

	for _, args := range [][]string{{"init", "--quiet", work}, {"-C", work, "add", "--", "Makefile", "mk", "dev"}} {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Env = makeEnv(map[string]string{"HOME": t.TempDir(), "GIT_CONFIG_NOSYSTEM": "1"})

		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v\n%s", args, err, out)
		}
	}

	return work
}
