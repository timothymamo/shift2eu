package architecture_test

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// unsetEnvValue is what the fakes below record for a variable the script left
// unset, so a test can tell an unset one from an empty one.
const unsetEnvValue = "<unset>"

// fakeGitleaksEnvTool is the gitleaks dev/gitleaks.sh finds in its cache: it
// records, per call, the two variables that point gitleaks at a configuration
// of somebody else's choosing (unsetEnvValue when the script left one unset),
// then each argument. It proves two things at once: that a run reached gitleaks
// at all, and what gitleaks was handed.
const fakeGitleaksEnvTool = `#!/bin/sh
{ printf '#gitleaks\t%s\t%s' "${GITLEAKS_CONFIG-<unset>}" "${GITLEAKS_CONFIG_TOML-<unset>}"; printf '\t%s' "$@"; printf '\n'; } >> "${SHIFT2EU_FAKE_GITLEAKS_RECORD}"
exit 0
`

// gitleaksCall is one call of the fake gitleaks: the values of GITLEAKS_CONFIG
// and GITLEAKS_CONFIG_TOML it saw, and the arguments the script gave it.
type gitleaksCall struct {
	Config     string
	ConfigTOML string
	Args       []string
}

// readGitleaksCalls reads the calls the fake gitleaks recorded, in order, or
// none when nothing was recorded.
func readGitleaksCalls(t *testing.T, path string) []gitleaksCall {
	t.Helper()

	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	if err != nil {
		t.Fatalf("read the fake gitleaks's record: %v", err)
	}

	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}

	var calls []gitleaksCall

	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		tool, rest, ok := strings.Cut(line, "\t")
		if !ok || tool != "#gitleaks" {
			t.Fatalf("record line %q is no fake gitleaks call", line)
		}

		fields := strings.Split(rest, "\t")
		if len(fields) < 2 {
			t.Fatalf("record line %q holds the variables of no call", line)
		}

		calls = append(calls, gitleaksCall{Config: fields[0], ConfigTOML: fields[1], Args: fields[2:]})
	}

	return calls
}

// gitleaksSandbox copies dev/gitleaks.sh into a directory of its own and places
// fakeGitleaksEnvTool where the script caches its pinned release, so the script
// runs the fake and fetches nothing. It returns that directory and the path of
// the fake's record.
func gitleaksSandbox(t *testing.T) (work, record string) {
	t.Helper()

	root, err := filepath.Abs(repoRoot)
	if err != nil {
		t.Fatalf("resolve %q: %v", repoRoot, err)
	}

	body, err := os.ReadFile(filepath.Join(root, "dev", "gitleaks.sh"))
	if err != nil {
		t.Fatalf("read dev/gitleaks.sh: %v", err)
	}

	version := pinnedVersion.FindStringSubmatch(string(body))
	if version == nil {
		t.Fatalf("dev/gitleaks.sh holds no version=\"...\" line, so this test cannot place the fake where the script caches it")
	}

	work = t.TempDir()
	if err := os.Mkdir(filepath.Join(work, "dev"), 0o700); err != nil {
		t.Fatalf("make dev: %v", err)
	}

	writeExecutable(t, filepath.Join(work, "dev", "gitleaks.sh"), body)

	cache := filepath.Join(work, ".cache", "gitleaks", version[1])
	if err := os.MkdirAll(cache, 0o700); err != nil { //nolint:gosec // G703: under the test's own temporary directory; the version is pinnedVersion's match in a tracked dev/ script
		t.Fatalf("make %s: %v", cache, err)
	}

	writeExecutable(t, filepath.Join(cache, "gitleaks"), []byte(fakeGitleaksEnvTool))

	return work, filepath.Join(t.TempDir(), "record")
}

// runGitleaksScript runs the sandbox's copy of dev/gitleaks.sh from the
// sandbox, with the fake gitleaks recording to record, and returns its combined
// output and error.
func runGitleaksScript(t *testing.T, work, record string) ([]byte, error) {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), filepath.Join(work, "dev", "gitleaks.sh"))
	cmd.Dir = work
	cmd.Env = makeEnv(map[string]string{"SHIFT2EU_FAKE_GITLEAKS_RECORD": record})

	return cmd.CombinedOutput()
}

// TestGitleaksScriptRefusesAConfigItDidNotChoose pins that dev/gitleaks.sh
// fails, names the file and runs no gitleaks when a .gitleaks.toml sits at the
// repository root, before it caches or runs anything: gitleaks reads that file
// whenever it exists, tracked or not, and it can allow whole rules or paths,
// so an untracked one would make a developer's make lint-core report less than
// CI's. test/lint refuses a tracked one. A symbolic link counts too, dangling
// or not, as gitleaks would follow one. The script runs from a directory of its
// own holding a copy of it, so the repository's root is never touched.
func TestGitleaksScriptRefusesAConfigItDidNotChoose(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		config string
		// link makes the config a dangling symbolic link instead of a file.
		link bool
	}{
		{name: "a .gitleaks.toml file", config: ".gitleaks.toml"},
		{name: "a dangling symbolic link", config: ".gitleaks.toml", link: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			work, record := gitleaksSandbox(t)

			config := filepath.Join(work, tc.config)

			var createErr error
			if tc.link {
				createErr = os.Symlink(filepath.Join(work, "missing.toml"), config)
			} else {
				createErr = os.WriteFile(config, []byte("[[rules]]\nid = \"an-allow-list\"\n"), 0o600)
			}

			if createErr != nil {
				t.Fatalf("create %s: %v", tc.config, createErr)
			}

			out, err := runGitleaksScript(t, work, record)
			if err == nil {
				t.Fatalf("dev/gitleaks.sh succeeded with %s present, want it to fail\n%s", tc.config, out)
			}

			// The refusal must name the file and say what it found: an error a
			// developer can act on, not a gitleaks run reporting other findings.
			for _, want := range []string{tc.config, "exists"} {
				if !strings.Contains(string(out), want) {
					t.Errorf("dev/gitleaks.sh with %s present said %q (%v), want it to name the file and say it exists, as dev/actionlint.sh does, so the run says why it stopped rather than scanning under a configuration of somebody else's choosing",
						tc.config, out, err)
				}
			}

			if calls := readGitleaksCalls(t, record); len(calls) != 0 {
				t.Errorf("dev/gitleaks.sh with %s present still ran gitleaks, %d time(s): %+v", tc.config, len(calls), calls)
			}
		})
	}
}

// TestGitleaksScriptNeverHandsGitleaksAConfigFromItsEnvironment pins that the
// two variables that point gitleaks at a configuration of somebody else's
// choosing never reach it: GITLEAKS_CONFIG and GITLEAKS_CONFIG_TOML can allow
// whole rules, so a developer's environment must not make make lint-core's scan
// report less than CI's. The script either unsets both before it runs gitleaks
// or refuses to run at all; what the fake gitleaks must never see is a value.
func TestGitleaksScriptNeverHandsGitleaksAConfigFromItsEnvironment(t *testing.T) {
	t.Parallel()

	work, record := gitleaksSandbox(t)

	cmd := exec.CommandContext(t.Context(), filepath.Join(work, "dev", "gitleaks.sh"))
	cmd.Dir = work
	cmd.Env = makeEnv(map[string]string{
		"SHIFT2EU_FAKE_GITLEAKS_RECORD": record,
		"GITLEAKS_CONFIG":               filepath.Join(work, "somebodys.toml"),
		"GITLEAKS_CONFIG_TOML":          "rules = []",
	})

	out, err := cmd.CombinedOutput()

	calls := readGitleaksCalls(t, record)
	if len(calls) == 0 {
		// It refused to run without a clean environment, which also leaves
		// gitleaks nothing to see.
		if err == nil {
			t.Fatalf("dev/gitleaks.sh with GITLEAKS_CONFIG and GITLEAKS_CONFIG_TOML set neither refused to run nor ran gitleaks\n%s", out)
		}

		return
	}

	if err != nil {
		t.Fatalf("dev/gitleaks.sh with GITLEAKS_CONFIG and GITLEAKS_CONFIG_TOML set failed after running gitleaks: %v\n%s", err, out)
	}

	for _, call := range calls {
		if call.Config != unsetEnvValue || call.ConfigTOML != unsetEnvValue {
			t.Errorf("dev/gitleaks.sh ran gitleaks with GITLEAKS_CONFIG=%q and GITLEAKS_CONFIG_TOML=%q, want both unset: either points gitleaks at a configuration that can silence rules, as the refused .gitleaks.toml would",
				call.Config, call.ConfigTOML)
		}
	}
}

// TestGitleaksScriptPassesTheRepositoryConfig pins that every gitleaks call
// dev/gitleaks.sh makes is given --config naming the repository's
// dev/gitleaks.toml (issue #975): the configuration adds the post-quantum age
// private key rule to gitleaks' defaults and lives at a non-default path, so a
// run that leaves --config out would not refuse such a key.
func TestGitleaksScriptPassesTheRepositoryConfig(t *testing.T) {
	t.Parallel()

	work, record := gitleaksSandbox(t)

	// The sandbox is a directory of its own, so the config the script passes is
	// copied beside its copy of the script when it exists in the repository.
	// When it is missing, the run still reaches the fake gitleaks and this test
	// fails on the missing --config, while
	// test/lint's TestDevGitleaksConfigAddsThePostQuantumAgeRule reports the
	// missing file.
	config, err := os.ReadFile(filepath.Join(repositoryRoot(t), "dev", "gitleaks.toml"))
	if err == nil {
		if err := os.WriteFile(filepath.Join(work, "dev", "gitleaks.toml"), config, 0o600); err != nil { //nolint:gosec // G703: under the test's own temporary directory; the name is this file's literal path in the sandbox
			t.Fatalf("write the sandbox's dev/gitleaks.toml: %v", err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("read dev/gitleaks.toml: %v", err)
	}

	out, err := runGitleaksScript(t, work, record)
	if err != nil {
		t.Fatalf("dev/gitleaks.sh failed: %v\n%s", err, out)
	}

	calls := readGitleaksCalls(t, record)
	if len(calls) == 0 {
		t.Fatal("dev/gitleaks.sh ran gitleaks no time, want it to run gitleaks with --config dev/gitleaks.toml")
	}

	want := filepath.Join(work, "dev", "gitleaks.toml")

	for i, call := range calls {
		value, ok := commandFlagValue(call.Args, "--config")
		if !ok {
			t.Errorf("dev/gitleaks.sh call %d ran gitleaks without --config: %q, want --config naming dev/gitleaks.toml so the post-quantum age key rule is loaded (issue #975)", i, call.Args)

			continue
		}

		got := value
		if !filepath.IsAbs(got) {
			got = filepath.Join(work, got)
		}

		if filepath.Clean(got) != want {
			t.Errorf("dev/gitleaks.sh call %d ran gitleaks with --config %q, want %q (issue #975)", i, value, want)
		}
	}
}

// gitleaksWorkflowCommand matches a workflow line that runs gitleaks in one of
// its scanning subcommands, the ones that report findings: git, stdin, dir,
// detect and protect. Flags may sit between gitleaks and its subcommand, each
// with or without an argument (gitleaks --no-banner git .,
// gitleaks --config other.toml git .). A line that runs dev/gitleaks.sh is no
// such line: the script runs gitleaks itself and passes --config (or -c)
// (issue #975).
var gitleaksWorkflowCommand = regexp.MustCompile(`\bgitleaks["']?(?:\s+--?\S+(?:\s+[^-\s]\S*)?)*?\s+(git|stdin|dir|detect|protect)\b`)

// gitleaksConfigOption matches a gitleaks configuration option (--config or
// -c) and its value, as a separate word or with =, quoted or not.
var gitleaksConfigOption = regexp.MustCompile(`(?:--config|-c)(?:=|\s+)["']?([^\s"']+)`)

// gitleaksWorkflowProblems returns one problem per line of the workflow document
// name that runs gitleaks in a scanning subcommand without --config (or -c)
// naming the repository's dev/gitleaks.toml (issue #975), and nothing when
// every line does. It runs on a whole document's text, so the test can feed it
// invented lines as well as the workflows' own.
func gitleaksWorkflowProblems(name, document string) []string {
	var problems []string

	for i, raw := range strings.Split(document, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "#") || !gitleaksWorkflowCommand.MatchString(line) {
			continue
		}

		options := gitleaksConfigOption.FindAllStringSubmatch(line, -1)
		if len(options) == 0 {
			problems = append(problems, fmt.Sprintf("%s line %d runs gitleaks without --config (or -c):\n  %s\nwant --config (or -c) naming the repository's dev/gitleaks.toml so the post-quantum keys in any case and the lower-case legacy keys are reported (issue #975)", name, i+1, line))

			continue
		}

		// pflag uses the last --config (or -c), so every one on the line must
		// name the repository's configuration: a second one would override the
		// first.
		for _, option := range options {
			if !namesRepositoryGitleaksConfig(option[1]) {
				problems = append(problems, fmt.Sprintf("%s line %d runs gitleaks with --config (or -c) %q, want the repository's dev/gitleaks.toml, as dev/gitleaks.toml or ${GITHUB_WORKSPACE}/dev/gitleaks.toml (issue #975):\n  %s", name, i+1, option[1], line))
			}
		}
	}

	return problems
}

// TestScheduledAuditWorkflowPassesGitleaksTheRepositoryConfig pins that every
// gitleaks command line of .github/workflows/scheduled-security-audit.yml, the
// history scan and the stdin scan, passes --config naming the repository's
// dev/gitleaks.toml (issue #975): the configuration adds the post-quantum age
// private key rule to gitleaks' defaults, and the workflow has no implicit
// .gitleaks.toml to read.
func TestScheduledAuditWorkflowPassesGitleaksTheRepositoryConfig(t *testing.T) {
	t.Parallel()

	document := string(readRepositoryFile(t, auditWorkflow))
	seen := map[string]bool{}

	for _, problem := range gitleaksWorkflowProblems(auditWorkflow, document) {
		t.Error(problem)
	}

	for _, raw := range strings.Split(document, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "#") {
			continue
		}

		if match := gitleaksWorkflowCommand.FindStringSubmatch(line); match != nil {
			seen[match[1]] = true
		}
	}

	for _, sub := range []string{"git", "stdin"} {
		if !seen[sub] {
			t.Errorf("%s holds no `gitleaks %s` command line, want the history scan and the publish job's stdin scan", auditWorkflow, sub)
		}
	}
}

// TestWorkflowScansPassGitleaksTheRepositoryConfig extends
// TestScheduledAuditWorkflowPassesGitleaksTheRepositoryConfig to every workflow:
// any gitleaks run in any scanning subcommand, in any .github/workflows/*.yml
// or *.yaml (GitHub runs both), must pass --config naming dev/gitleaks.toml,
// because a run without it scans under gitleaks' embedded defaults alone and
// would not refuse a post-quantum age private key (issue #975). CI's history
// scan runs dev/gitleaks.sh, which passes the flag itself;
// TestGitleaksScriptPassesTheRepositoryConfig pins that.
func TestWorkflowScansPassGitleaksTheRepositoryConfig(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(repositoryRoot(t), ".github", "workflows")

	dirents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read .github/workflows: %v", err)
	}

	workflows := 0

	for _, dirent := range dirents {
		if dirent.IsDir() || (!strings.HasSuffix(dirent.Name(), ".yml") && !strings.HasSuffix(dirent.Name(), ".yaml")) {
			continue
		}

		workflows++

		name := path.Join(".github", "workflows", dirent.Name())

		for _, problem := range gitleaksWorkflowProblems(name, string(readRepositoryFile(t, name))) {
			t.Error(problem)
		}
	}

	if workflows == 0 {
		t.Fatal(".github/workflows holds no .yml or .yaml file, want the workflows whose gitleaks runs this test reads")
	}
}

// TestGitleaksWorkflowLinesNeedTheRepositoryConfig pins gitleaksWorkflowProblems
// itself with invented workflow lines: every scanning subcommand is seen, each
// needs --config naming the repository's dev/gitleaks.toml, while a line that
// runs dev/gitleaks.sh and a comment that mentions gitleaks need nothing.
func TestGitleaksWorkflowLinesNeedTheRepositoryConfig(t *testing.T) {
	t.Parallel()

	const config = "--config dev/gitleaks.toml"

	tests := []struct {
		name string
		line string
		// wantRefused says whether the line must be refused.
		wantRefused bool
		// wantFragment is what the refusal must name.
		wantFragment string
	}{
		{name: "gitleaks git with the repository configuration", line: "          timeout 15m gitleaks git " + config + " --redact ."},
		{name: "gitleaks stdin with the repository configuration", line: "          if ! gitleaks stdin " + config + " < result.json; then"},
		{name: "gitleaks dir with the repository configuration", line: "run: gitleaks dir " + config + " ."},
		{name: "gitleaks detect with the repository configuration", line: "run: gitleaks detect " + config},
		{name: "gitleaks protect with the repository configuration", line: "run: gitleaks protect " + config},
		{name: "gitleaks dir without --config (or -c)", line: "run: gitleaks dir .", wantRefused: true, wantFragment: "without --config (or -c)"},
		{name: "gitleaks detect without --config (or -c)", line: "run: gitleaks detect --redact", wantRefused: true, wantFragment: "without --config (or -c)"},
		{name: "gitleaks stdin without --config (or -c)", line: "run: gitleaks stdin < result.json", wantRefused: true, wantFragment: "without --config (or -c)"},
		{name: "gitleaks dir with a configuration of its own", line: "run: gitleaks dir --config ./somebody.toml .", wantRefused: true, wantFragment: `--config (or -c) "./somebody.toml"`},
		{name: "gitleaks dir with the repository configuration through =", line: "run: gitleaks dir --config=dev/gitleaks.toml ."},
		{name: "gitleaks with a flag before the subcommand and the repository configuration", line: "run: gitleaks --no-banner git --config dev/gitleaks.toml ."},
		{name: "gitleaks with --config before the subcommand and the repository configuration", line: "run: gitleaks --config dev/gitleaks.toml git ."},
		{name: "gitleaks with -c before the subcommand and the repository configuration", line: "run: gitleaks git -c dev/gitleaks.toml ."},
		{name: "gitleaks with --config before the subcommand and another configuration", line: "run: gitleaks --config other.toml git .", wantRefused: true, wantFragment: `--config (or -c) "other.toml"`},
		{name: "gitleaks with -c before the subcommand and another configuration", line: "run: gitleaks -c other.toml git .", wantRefused: true, wantFragment: `--config (or -c) "other.toml"`},
		{name: "gitleaks with a flag before the subcommand and no --config (or -c)", line: "run: gitleaks --no-banner git .", wantRefused: true, wantFragment: "without --config (or -c)"},
		{name: "gitleaks git with the repository configuration and then another one", line: "run: gitleaks git --config dev/gitleaks.toml --config other.toml .", wantRefused: true, wantFragment: `--config (or -c) "other.toml"`},
		{name: "gitleaks git with the repository configuration and then another one through -c", line: "run: gitleaks git --config dev/gitleaks.toml -c other.toml .", wantRefused: true, wantFragment: `--config (or -c) "other.toml"`},
		{name: "gitleaks git with a configuration of its own through =", line: "run: gitleaks git --config=other.toml .", wantRefused: true, wantFragment: `--config (or -c) "other.toml"`},
		{name: "gitleaks git with a configuration of its own through -c=", line: "run: gitleaks git -c=other.toml .", wantRefused: true, wantFragment: `--config (or -c) "other.toml"`},
		{name: "a line that runs dev/gitleaks.sh", line: "run: dev/gitleaks.sh"},
		{name: "a comment that mentions gitleaks dir", line: "# gitleaks dir . scans a directory"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			problems := gitleaksWorkflowProblems("a-workflow.yml", tc.line)

			if !tc.wantRefused {
				if len(problems) != 0 {
					t.Fatalf("gitleaksWorkflowProblems refused %q, want it accepted: %q", tc.line, problems)
				}

				return
			}

			if len(problems) == 0 {
				t.Fatalf("gitleaksWorkflowProblems accepted %q, want it refused: %s", tc.line, tc.name)
			}

			if !slices.ContainsFunc(problems, func(problem string) bool {
				return strings.Contains(problem, tc.wantFragment)
			}) {
				t.Errorf("gitleaksWorkflowProblems refused %q with %q, want one problem naming %q", tc.line, problems, tc.wantFragment)
			}
		})
	}
}

// namesRepositoryGitleaksConfig reports whether value is the repository's
// dev/gitleaks.toml, relative to the checkout or through GITHUB_WORKSPACE.
func namesRepositoryGitleaksConfig(value string) bool {
	switch path.Clean(value) {
	case "dev/gitleaks.toml", "${GITHUB_WORKSPACE}/dev/gitleaks.toml", "$GITHUB_WORKSPACE/dev/gitleaks.toml":
		return true
	default:
		return false
	}
}

// commandFlagValue returns the value args give flag, either as the word after
// it or with =, and whether they hold flag at all. A flag at the very end of
// the arguments has no value.
func commandFlagValue(args []string, flag string) (string, bool) {
	for i, arg := range args {
		switch {
		case arg == flag:
			if i+1 >= len(args) {
				return "", true
			}

			return args[i+1], true
		case strings.HasPrefix(arg, flag+"="):
			return strings.TrimPrefix(arg, flag+"="), true
		}
	}

	return "", false
}

// curlFlagValue returns the value the curl arguments give flag, the word after
// it, and whether they hold flag at all. A flag at the very end of the
// arguments has no value.
func curlFlagValue(args []string, flag string) (string, bool) {
	i := slices.Index(args, flag)
	if i < 0 {
		return "", false
	}

	if i+1 >= len(args) {
		return "", true
	}

	return args[i+1], true
}

// TestPinnedToolScriptsDownloadWithCurlsTransportLimits pins how
// dev/actionlint.sh and dev/gitleaks.sh download their pinned release:
// over HTTPS and nothing else (--proto =https), with TLS 1.2 at least
// (--tlsv1.2), with a deadline on the connection and on the whole transfer
// (--connect-timeout 20, --max-time 120), and with a retry budget. A redirect
// to another scheme would otherwise hand the run an archive from wherever, and
// a stalled server would hold make lint-core, so CI's Lint check, open with no
// deadline of its own. The curl is a fake that fails without writing, so the
// script stops after the one call whose arguments this test reads.
func TestPinnedToolScriptsDownloadWithCurlsTransportLimits(t *testing.T) {
	t.Parallel()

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
			})

			if out, err := cmd.CombinedOutput(); err == nil {
				t.Fatalf("%s succeeded although its curl fails without writing an archive, want it to fail\n%s", script, out)
			}

			calls := readToolCalls(t, record)
			if names := toolNames(calls); !slices.Equal(names, []string{"curl"}) {
				t.Fatalf("%s made the calls %q, want exactly one curl and nothing run", script, names)
			}

			args := calls[0].Args

			for _, tc := range []struct{ flag, value string }{
				{"--proto", "=https"},
				{"--tlsv1.2", ""},
				{"--connect-timeout", "20"},
				{"--max-time", "120"},
			} {
				got, ok := curlFlagValue(args, tc.flag)
				switch {
				case !ok:
					t.Errorf("%s downloads its release without %s, want `%s %s`: the pinned archive is fetched over HTTPS with TLS 1.2 and a deadline, never over a scheme or for as long as a server likes\n%s",
						script, tc.flag, tc.flag, tc.value, args)
				case tc.value != "" && got != tc.value:
					t.Errorf("%s downloads its release with `%s %s`, want `%s %s`\n%s", script, tc.flag, got, tc.flag, tc.value, args)
				}
			}

			retry, ok := curlFlagValue(args, "--retry")
			switch {
			case !ok:
				t.Errorf("%s downloads its release without --retry, want a retry budget: one failed download must not be the whole run's answer\n%s", script, args)
			default:
				count, err := strconv.Atoi(retry)
				if err != nil || count < 1 {
					t.Errorf("%s downloads its release with --retry %q, want a positive number of retries\n%s", script, retry, args)
				}
			}
		})
	}
}
