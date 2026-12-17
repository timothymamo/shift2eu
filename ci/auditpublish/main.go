package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"os/signal"
	"time"

	"github.com/timothymamo/shift2eu/ci/auditpublish/internal/github"
	"github.com/timothymamo/shift2eu/ci/auditpublish/internal/publish"
)

func main() {
	// SIGINT cancels the run's context and so every running gh call and
	// gitleaks scan. SIGTERM would need syscall, which no audit package may
	// import; every call and scan is bounded by its own deadline instead (ADR
	// 0040, "Deadlines and signals").
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)

	code := run(ctx, os.Args[1:], os.LookupEnv, time.Now, os.Stdout, os.Stderr)

	stop()
	os.Exit(code)
}

// secretVariables are the names whose presence alone, even set to nothing,
// refuses the run: none belongs in the publish program's environment (ADR
// 0040).
var secretVariables = []string{
	"AUDIT_APP_PRIVATE_KEY",
	"AUDIT_MODEL_PRIVATE_KEY",
	"AUDIT_PUBLISH_PRIVATE_KEY",
	"CLAUDE_CODE_OAUTH_TOKEN",
}

// usageText is what a command line the run cannot parse writes to stderr: a
// constant, which never holds a value of the command line or the environment.
const usageText = "usage: auditpublish artifacts -job model|publish -gh <path> -tmp <dir>\n" +
	"       auditpublish image -result <path> -gh <path> -tmp <dir>\n" +
	"       auditpublish publish -result <path> -reports <dir> -gh <path> -gitleaks <path> -tmp <dir>\n"

// stalenessUsage is what a staleness command line the run cannot parse writes
// to stderr: the skills' subcommand, apart from the workflow's usage text.
const stalenessUsage = "usage: auditpublish staleness -workflow <path> -state <path> -runs <path> -added <path> -shallow <path>\n"

// publishServerURL is the one GITHUB_SERVER_URL the image and publish
// subcommands accept: the report, the commit message and the pull request
// name the run's URL on it, and an attestation's workflow names it.
const publishServerURL = "https://github.com"

// errUsage is a command line the run cannot use: the configuration's outcome,
// with usageText on stderr.
var errUsage = errors.New("usage")

// errSummary is a step summary the run cannot append its line to: the
// configuration's outcome, which a run that would have passed prints instead.
var errSummary = configError(publish.CheckStepSummary)

// configError is a configuration the entry point refuses, named by check, one
// of the core's fixed list: the run's line names the check, never a value.
func configError(check publish.FailedCheck) error {
	return publish.Refuse(check, publish.ErrConfig)
}

// outcomeFunc maps a subcommand's error to its one line and exit code.
type outcomeFunc func(error) (string, int)

// run is the entry point with its arguments, the step's environment as a
// lookup function, the clock the run's UTC date is read from, and where its
// one line goes; it returns the exit code. A test passes its own lookup and
// clock. It reads exactly the variables the package's documentation names.
//
// The staleness subcommand, the skills' check, runs first and alone: it reads
// no variable, writes no step summary, prints its own one line to stdout and
// exits 0 (alive), 1 (stale or unknown) or 9 (a command line it cannot use).
//
// Every other run first asks for AUDIT_APP_PRIVATE_KEY,
// AUDIT_MODEL_PRIVATE_KEY, AUDIT_PUBLISH_PRIVATE_KEY and
// CLAUDE_CODE_OAUTH_TOKEN, and refuses a run in whose environment any is set
// at all (configuration invalid, exit 9) before it reads anything else. Then
// it opens the step summary and runs the one subcommand its first argument
// names: artifacts, image or publish. Its one line goes to stdout and is
// appended to the step summary, whatever the outcome (finish).
func run(ctx context.Context, args []string, lookup func(string) (string, bool), now func() time.Time, stdout, stderr io.Writer) int {
	// The staleness check is the skills' (PRD #175 milestone 3), never a
	// workflow step's: it holds no token and reads no variable, so it is
	// dispatched before the secret-name refusal, which configures none of what
	// it does.
	if len(args) > 0 && args[0] == "staleness" {
		return staleness(args[1:], now, stdout, stderr)
	}

	for _, name := range secretVariables {
		if _, set := lookup(name); set {
			return finish(stdout, openSummary(lookup), github.ArtifactsOutcome, configError(publish.CheckSecretSet))
		}
	}

	summary := openSummary(lookup)

	var (
		outcome outcomeFunc = github.ArtifactsOutcome
		err     error
	)

	switch {
	case len(args) > 0 && args[0] == "artifacts":
		err = artifacts(ctx, args[1:], lookup, now)
	case len(args) > 0 && args[0] == "image" && summary == nil:
		// A report subcommand refuses a summary it cannot append its line to
		// before it starts, so it makes no gh call at all.
		outcome, err = github.ImageOutcome, errSummary
	case len(args) > 0 && args[0] == "image":
		outcome = github.ImageOutcome
		err = image(ctx, args[1:], lookup, now)
	case len(args) > 0 && args[0] == "publish" && summary == nil:
		// The same refusal: a publish that could not report its outcome would
		// leave a pull request and issues behind a configuration line.
		outcome, err = publishOutcome(github.Published{}), errSummary
	case len(args) > 0 && args[0] == "publish":
		var p github.Published

		p, err = publishRun(ctx, args[1:], lookup, now)
		outcome = publishOutcome(p)
	default:
		err = errUsage
	}

	if errors.Is(err, errUsage) {
		_, _ = io.WriteString(stderr, usageText)
		err = configError(publish.CheckUsage)
	}

	return finish(stdout, summary, outcome, err)
}

// publishOutcome maps the publish subcommand's error to its line, with the
// counts of what it published.
func publishOutcome(p github.Published) outcomeFunc {
	return func(e error) (string, int) {
		o := publish.OutcomeOf(e).WithCounts(p.Public, p.Private)

		return o.Summary(), o.Code()
	}
}

// parseFlags parses a subcommand's flags, each of which must be given, and
// refuses (errUsage) an unknown flag, an argument after them and a flag left
// empty.
func parseFlags(name string, args []string, names ...string) (map[string]string, error) {
	return parseFlagsWith(name, args, nil, names...)
}

// toolsFlag is the image and publish subcommands' one optional flag: the
// decrypted checks-publish archive's directory, whose tool outputs bind the
// result's tool rules (issue #1044). Given, it must be absolute and clean.
const toolsFlag = "tools"

// parseFlagsWith is parseFlags with optional flags besides the required
// names: an optional flag may be left out, and is then absent from the map.
func parseFlagsWith(name string, args []string, optional []string, names ...string) (map[string]string, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	values := make(map[string]*string, len(names)+len(optional))
	for _, list := range [][]string{names, optional} {
		for _, n := range list {
			values[n] = fs.String(n, "", "")
		}
	}

	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		return nil, errUsage
	}

	out := make(map[string]string, len(names)+len(optional))

	for _, n := range names {
		if *values[n] == "" {
			return nil, errUsage
		}

		out[n] = *values[n]
	}

	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })

	for _, n := range optional {
		if !given[n] {
			continue
		}

		if *values[n] == "" {
			return nil, errUsage
		}

		out[n] = *values[n]
	}

	return out, nil
}

// artifacts is the artifacts subcommand: it parses its command line, reads
// the step's environment, and checks the run's artifacts against the job's.
// Its error carries a class alone (errUsage, publish.ErrConfig or one of
// CheckArtifacts').
func artifacts(ctx context.Context, args []string, lookup func(string) (string, bool), now func() time.Time) error {
	fs := flag.NewFlagSet("artifacts", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	jobName := fs.String("job", "", "model or publish")
	ghPath := fs.String("gh", "", "gh's absolute path")
	tempDir := fs.String("tmp", "", "an existing absolute temporary directory")

	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		return errUsage
	}

	var job github.Job

	switch *jobName {
	case "model":
		job = github.JobModel
	case "publish":
		job = github.JobPublish
	default:
		return errUsage
	}

	token, ok := lookup("GH_TOKEN")
	if !ok {
		return configError(publish.CheckToken)
	}

	serverURL, _ := lookup("GITHUB_SERVER_URL")
	repository, _ := lookup("GITHUB_REPOSITORY")
	runID, _ := lookup("GITHUB_RUN_ID")

	date := now().UTC().Format(time.DateOnly)

	// NewRun's refusal names its own check, in the core's fixed words.
	if _, err := publish.NewRun(serverURL, repository, runID, date); err != nil {
		return err
	}

	// The artifact check reads one listing: its client is read-only by
	// construction and writes nothing.
	client, err := github.NewArtifactsClient(github.ClientConfig{
		GHPath:  *ghPath,
		Token:   github.NewToken(token),
		TempDir: *tempDir,
		Scope:   github.Scope{Repository: repository, RunID: runID, Date: date},
	})
	if err != nil {
		return err
	}

	artifact, checkErr := github.CheckArtifacts(ctx, client, job)
	if err := errors.Join(checkErr, client.Close()); err != nil {
		return err
	}

	// Only a checked listing is handed on: the download step reads the
	// artifact's ID and digest from this file and lists nothing again.
	return github.WriteArtifact(*tempDir, artifact)
}

// reportEnv is what the image and publish subcommands read of the step's
// environment besides the step summary.
type reportEnv struct {
	token  github.Token
	run    publish.Run
	commit string
}

// readReportEnv reads GH_TOKEN, GITHUB_SERVER_URL, GITHUB_REPOSITORY,
// GITHUB_RUN_ID and GITHUB_SHA, and refuses (publish.ErrConfig) a missing
// token, a server URL other than exactly https://github.com, a run NewRun
// refuses and a GITHUB_SHA that is not 40 lowercase hex.
func readReportEnv(lookup func(string) (string, bool), now func() time.Time) (reportEnv, error) {
	token, ok := lookup("GH_TOKEN")
	serverURL, _ := lookup("GITHUB_SERVER_URL")
	repository, _ := lookup("GITHUB_REPOSITORY")
	runID, _ := lookup("GITHUB_RUN_ID")
	commit, _ := lookup("GITHUB_SHA")

	switch {
	case !ok || token == "":
		return reportEnv{}, configError(publish.CheckToken)
	case serverURL != publishServerURL:
		return reportEnv{}, configError(publish.CheckServerURLGitHub)
	case !isCommit(commit):
		return reportEnv{}, configError(publish.CheckSHA)
	}

	// NewRun's refusal names its own check, in the core's fixed words.
	r, err := publish.NewRun(serverURL, repository, runID, now().UTC().Format(time.DateOnly))
	if err != nil {
		return reportEnv{}, err
	}

	return reportEnv{token: github.NewToken(token), run: r, commit: commit}, nil
}

// isCommit reports whether s is 40 lowercase hex.
func isCommit(s string) bool {
	if len(s) != 40 {
		return false
	}

	for i := range len(s) {
		if c := s[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}

	return true
}

// scopeOf is the GitHub side's scope of a report subcommand's run.
func (e reportEnv) scopeOf() github.Scope {
	return github.Scope{Repository: e.run.Repository, RunID: e.run.ID, Date: e.run.Date, Commit: e.commit}
}

// image is the image subcommand: it reads the result and checks, on a
// read-only client with the job's token, that the result's tag is a release
// and its image digest has the release workflow's provenance attestation
// (PRD #175, maintainer decision 2). Its error carries a class alone.
func image(ctx context.Context, args []string, lookup func(string) (string, bool), now func() time.Time) error {
	flags, err := parseFlagsWith("image", args, []string{toolsFlag}, "result", "gh", "tmp")
	if err != nil {
		return err
	}

	env, err := readReportEnv(lookup, now)
	if err != nil {
		return err
	}

	result, err := github.LoadResult(flags["result"], env.commit)
	if err != nil {
		return err
	}

	// The tool rule binding (issue #1044, decision B8): in this step, before
	// the publish job mints the App's write token, so a result it refuses has
	// no write token minted.
	if tools, ok := flags[toolsFlag]; ok {
		if err := github.CheckToolRules(tools, result); err != nil {
			return err
		}
	}

	client, err := github.NewImageClient(github.ClientConfig{
		GHPath:  flags["gh"],
		Token:   env.token,
		TempDir: flags["tmp"],
		Scope:   env.scopeOf(),
	})
	if err != nil {
		return err
	}

	checkErr := github.CheckRelease(ctx, client, result.ReleaseTag)
	if checkErr == nil {
		checkErr = github.CheckImageDigest(ctx, client, result.ReleaseTag, result.ImageDigest)
	}

	return errors.Join(checkErr, client.Close())
}

// publishRun is the publish subcommand: it reads its flags and the step's
// environment, AUDIT_FINGERPRINT_KEY included, builds the publish client and
// the gitleaks scanner, and runs github.Publish. Its error carries a class
// alone.
func publishRun(ctx context.Context, args []string, lookup func(string) (string, bool), now func() time.Time) (github.Published, error) {
	flags, err := parseFlagsWith("publish", args, []string{toolsFlag}, "result", "reports", "gh", "gitleaks", "tmp")
	if err != nil {
		return github.Published{}, err
	}

	env, err := readReportEnv(lookup, now)
	if err != nil {
		return github.Published{}, err
	}

	keyText, _ := lookup("AUDIT_FINGERPRINT_KEY")

	key, err := publish.NewFingerprintKey([]byte(keyText))
	if err != nil {
		return github.Published{}, configError(publish.CheckFingerprintKey)
	}

	client, err := github.NewPublishClient(github.ClientConfig{
		GHPath:  flags["gh"],
		Token:   env.token,
		TempDir: flags["tmp"],
		Scope:   env.scopeOf(),
	})
	if err != nil {
		return github.Published{}, err
	}

	scanner, err := github.NewGitleaks(github.GitleaksConfig{Path: flags["gitleaks"], TempDir: flags["tmp"]})
	if err != nil {
		return github.Published{}, errors.Join(err, client.Close())
	}

	published, publishErr := github.Publish(ctx, github.PublishConfig{
		ResultPath: flags["result"],
		ReportsDir: flags["reports"],
		ToolsDir:   flags[toolsFlag],
		Run:        env.run,
		Key:        key,
		Client:     client,
		Gitleaks:   scanner,
	})

	if err := errors.Join(publishErr, scanner.Close(), client.Close()); err != nil {
		return github.Published{}, err
	}

	return published, nil
}

// The staleness subcommand's lines: alive, and the line a stale schedule or
// an unreadable input prints before the core's or the reader's reason. Exit 0
// is alive, 1 is stale or unknown, 9 a command line it cannot use.
const (
	stalenessAlive   = "audit schedule alive"
	stalenessUnknown = "audit schedule unknown, so failed closed: see runbook step 9: "
)

// staleness is the staleness subcommand (PRD #175 milestone 3, ADR 0040, "The
// staleness check"): it reads the five files its flags name, written by the
// caller's own gh and git, asks the core whether the audit's schedule is
// alive at now, and prints one line: stalenessAlive, the core's error, or
// stalenessUnknown and the reason an input could not be read. It holds no
// token, starts no program and opens no connection.
func staleness(args []string, now func() time.Time, stdout, stderr io.Writer) int {
	flags, err := parseFlags("staleness", args, "workflow", "state", "runs", "added", "shallow")
	if err != nil {
		_, _ = io.WriteString(stderr, stalenessUsage)
		o := publish.OutcomeOf(configError(publish.CheckUsage))
		_, _ = io.WriteString(stdout, o.Summary()+"\n")

		return o.Code()
	}

	in, err := github.ReadStaleness(github.StalenessFiles{
		Workflow: flags["workflow"],
		State:    flags["state"],
		Runs:     flags["runs"],
		Added:    flags["added"],
		Shallow:  flags["shallow"],
	})
	if err != nil {
		_, _ = io.WriteString(stdout, stalenessUnknown+err.Error()+"\n")

		return 1
	}

	in.Now = now().UTC()

	if err := publish.CheckStaleness(in); err != nil {
		_, _ = io.WriteString(stdout, err.Error()+"\n")

		return 1
	}

	_, _ = io.WriteString(stdout, stalenessAlive+"\n")

	return 0
}

// openSummary opens GITHUB_STEP_SUMMARY for appending, and returns nil when
// it is unset, not an absolute path or cannot be opened: the runner makes the
// file, so the run never creates one.
func openSummary(lookup func(string) (string, bool)) *os.File {
	path, ok := lookup("GITHUB_STEP_SUMMARY")
	if !ok || path == "" || path[0] != '/' {
		return nil
	}

	//nolint:gosec // G304: the runner's step summary, an absolute path; opened to append the run's one line, never read
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return nil
	}

	return f
}

// finish writes the one line of the run's error (outcome) to stdout and
// appends it to the step summary, and returns its code. A summary that could
// not be opened, written or closed fails the run closed: a run that would
// have passed prints the configuration's line instead and exits 9
// (configuration invalid), and a run that already failed keeps its own line
// and code. Either way the line on stdout is the run's only one.
func finish(stdout io.Writer, summary *os.File, outcome outcomeFunc, err error) int {
	line, code := outcome(err)

	if summary == nil {
		if code == 0 {
			line, code = outcome(errSummary)
		}

		_, _ = io.WriteString(stdout, line+"\n")

		return code
	}

	_, writeErr := io.WriteString(summary, line+"\n")
	closeErr := summary.Close()

	if (writeErr != nil || closeErr != nil) && code == 0 {
		line, code = outcome(errSummary)
	}

	_, _ = io.WriteString(stdout, line+"\n")

	return code
}
